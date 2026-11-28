package application

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Hooks are process-scoped, not content-generation-scoped. A successful
// startup returns an optional cleanup; a failed startup owns its own cleanup.
type Cleanup func(context.Context) error
type Hook struct {
	ID    string
	Start func(context.Context) (Cleanup, error)
}
type Lifecycle struct {
	once     sync.Once
	cleanups []started
	err      error
}
type started struct {
	id      string
	cleanup Cleanup
}

func validateHooks(hooks []Hook) error {
	seen := map[string]bool{}
	for _, h := range hooks {
		if !safeID.MatchString(h.ID) || h.Start == nil || seen[h.ID] {
			return fmt.Errorf("invalid or duplicate application hook %q", h.ID)
		}
		seen[h.ID] = true
	}
	return nil
}

// Start validates before side effects. Rollback uses a fresh context even
// if startup was canceled. Callbacks must honor context deadlines.
func Start(ctx context.Context, hooks []Hook) (*Lifecycle, error) {
	if err := validateHooks(hooks); err != nil {
		return nil, err
	}
	l := &Lifecycle{}
	for _, h := range hooks {
		if err := ctx.Err(); err != nil {
			return nil, rollback(l, err)
		}
		cleanup, err := h.Start(ctx)
		if err != nil {
			return nil, rollback(l, fmt.Errorf("start hook %s: %w", h.ID, err))
		}
		if cleanup != nil {
			l.cleanups = append(l.cleanups, started{h.ID, cleanup})
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, rollback(l, err)
	}
	return l, nil
}
func rollback(l *Lifecycle, err error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return errors.Join(err, l.Stop(ctx))
}

// Stop is idempotent and attempts every cleanup in reverse order, including
// when one fails. The first caller supplies the shutdown context.
func (l *Lifecycle) Stop(ctx context.Context) error {
	l.once.Do(func() {
		for i := len(l.cleanups) - 1; i >= 0; i-- {
			c := l.cleanups[i]
			if err := c.cleanup(ctx); err != nil {
				l.err = errors.Join(l.err, fmt.Errorf("stop hook %s: %w", c.id, err))
			}
		}
		l.cleanups = nil
	})
	return l.err
}
