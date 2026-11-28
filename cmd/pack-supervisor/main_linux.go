//go:build linux

// A small standalone supervisor: no Markdown, compression or server imports.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type options struct {
	tool, root, output, checkpoints string
	workers, step, retries          int
}

func main() {
	var o options
	flag.StringVar(&o.tool, "tool", "", "absolute or relative path to built site CLI")
	flag.StringVar(&o.root, "root", "content/blogs", "source root")
	flag.StringVar(&o.output, "output", "", "new package path")
	flag.StringVar(&o.checkpoints, "checkpoints", "", "private checkpoint directory")
	flag.IntVar(&o.workers, "workers", 0, "0=auto, 1..8 explicit")
	flag.IntVar(&o.step, "step", 16, "maximum new locales per child invocation")
	flag.IntVar(&o.retries, "retries", 3, "total SIGKILL retries (0..5)")
	flag.Parse()
	if flag.NArg() != 0 || o.tool == "" || o.output == "" || o.checkpoints == "" || o.workers < 0 || o.workers > 8 || o.step < 1 || o.step > 10000 || o.retries < 0 || o.retries > 5 {
		fmt.Fprintln(os.Stderr, "invalid supervisor options; see -help")
		os.Exit(2)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, o, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(ctx context.Context, o options, stdout, stderr io.Writer) error {
	tool, err := filepath.Abs(o.tool)
	if err != nil {
		return err
	}
	info, err := os.Stat(tool)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return fmt.Errorf("site CLI must be a regular executable")
	}
	if _, err = os.Lstat(o.output); !os.IsNotExist(err) {
		return fmt.Errorf("destination already exists or unavailable")
	}
	root, err := filepath.EvalSymlinks(o.root)
	if err != nil {
		return err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return err
	}
	for _, path := range []string{o.output, o.checkpoints} {
		parent, err := filepath.EvalSymlinks(filepath.Dir(path))
		if err != nil {
			return err
		}
		parent, err = filepath.Abs(parent)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, filepath.Join(parent, filepath.Base(path)))
		if err != nil {
			return err
		}
		if rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("output and checkpoints must be outside source tree")
		}
	}
	// Only one supervisor per output path. Worker independently locks private
	// checkpoints and exclusively publishes. No lock file deletion on exit.
	parent, err := filepath.EvalSymlinks(filepath.Dir(o.output))
	if err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(parent, "."+filepath.Base(o.output)+".supervisor.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	fi, err := lock.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("invalid supervisor lock")
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("output supervisor busy: %w", err)
	}
	if _, err = os.Lstat(o.output); !os.IsNotExist(err) {
		return fmt.Errorf("destination already exists or unavailable")
	}
	workers, step, retries := o.workers, o.step, 0
	for cycle := 0; cycle < 10001+o.retries; cycle++ {
		if err = ctx.Err(); err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, tool, "content", "--root", o.root, "--workers", fmt.Sprint(workers), "--unit", "locale", "pack", o.output, o.checkpoints, fmt.Sprint(step))
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error {
			e := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			if errors.Is(e, syscall.ESRCH) {
				return os.ErrProcessDone
			}
			return e
		}
		if retries > 0 {
			cmd.Env = append(os.Environ(), "GOMAXPROCS=1")
			if os.Getenv("GOMEMLIMIT") == "" {
				cmd.Env = append(cmd.Env, "GOMEMLIMIT=32MiB")
			}
		}
		fmt.Fprintf(stdout, "Supervisor cycle=%d workers=%d step=%d retries=%d\n", cycle+1, workers, step, retries)
		err = cmd.Run()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_, statErr := os.Lstat(o.output)
		if err == nil {
			if statErr == nil {
				return nil
			}
			if !os.IsNotExist(statErr) {
				return statErr
			}
			continue
		}
		// If a child was killed after exclusive publication, do not overwrite or
		// silently claim success. The operator can verify the existing artifact.
		if !os.IsNotExist(statErr) {
			return fmt.Errorf("worker failed with destination present; verify manually: %w", err)
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return err
		}
		status, ok := exit.Sys().(syscall.WaitStatus)
		if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
			return fmt.Errorf("worker failed (not retryable): %w", err)
		}
		if retries >= o.retries {
			return fmt.Errorf("worker interruption retry budget exhausted: %w", err)
		}
		retries++
		workers, step = 1, 1
		fmt.Fprintf(stderr, "Worker interrupted by SIGKILL (cause unknown); resuming with one worker and one locale, retry %d/%d\n", retries, o.retries)
		timer := time.NewTimer(time.Duration(1<<retries) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return fmt.Errorf("supervisor cycle budget exhausted")
}
