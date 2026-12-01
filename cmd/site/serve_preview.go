package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/NullifiedSec/potato/internal/content/compiler"
)

func previewAddress(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	n, err := strconv.Atoi(port)
	if ip == nil || !ip.IsLoopback() || err != nil || n < 0 || n > 65535 {
		return fmt.Errorf("preview requires numeric loopback address")
	}
	return nil
}
func previewPassword(path string) ([32]byte, error) {
	var empty [32]byte
	info, err := os.Lstat(path)
	if err != nil {
		return empty, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 257 {
		return empty, fmt.Errorf("password file must be private regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return empty, err
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !os.SameFile(info, current) {
		return empty, fmt.Errorf("password file changed")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 258))
	if err != nil {
		return empty, err
	}
	password := strings.TrimSuffix(string(raw), "\n")
	if len(password) < 32 || len(password) > 256 {
		return empty, fmt.Errorf("preview password must have 32–256 printable ASCII characters")
	}
	for _, c := range password {
		if c < 33 || c > 126 {
			return empty, fmt.Errorf("preview password must be printable ASCII without spaces")
		}
	}
	return sha256.Sum256([]byte(password)), nil
}
func previewHandler(document []byte, locale string, pin [32]byte) http.Handler {
	// Immutable snapshot; no filesystem or compiler access from HTTP.
	document = append([]byte(nil), document...)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		if r.TLS == nil {
			http.Error(w, "TLS required", 400)
			return
		}
		if len(r.RequestURI) > 4096 || r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
			http.Error(w, "Invalid request", 400)
			return
		}
		user, password, ok := r.BasicAuth()
		actual := sha256.Sum256([]byte(password))
		if !ok || len(r.Header.Values("Authorization")) != 1 || user != "preview" || subtle.ConstantTimeCompare(pin[:], actual[:]) != 1 {
			h.Set("WWW-Authenticate", `Basic realm="Private preview", charset="UTF-8"`)
			http.Error(w, "Authentication required", 401)
			return
		}
		if r.RequestURI != "/" {
			http.NotFound(w, r)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			h.Set("Allow", "GET, HEAD")
			http.Error(w, "Method not allowed", 405)
			return
		}
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Language", locale)
		h.Set("Content-Length", strconv.Itoa(len(document)))
		if r.Method == "GET" {
			_, _ = w.Write(document)
		} else {
			w.WriteHeader(200)
		}
	})
}
func servePreview(root, id, locale, address, passwordFile, certFile, keyFile string) error {
	if err := previewAddress(address); err != nil {
		return err
	}
	pin, err := previewPassword(passwordFile)
	if err != nil {
		return err
	}
	info, err := os.Lstat(keyFile)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("TLS private key must be private regular file")
	}
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return err
	}
	document, err := compiler.ProtectedPreview(root, id, locale)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	defer l.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{Handler: previewHandler(document, locale, pin), TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}}, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 16 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	done := make(chan error, 1)
	go func() { done <- srv.ServeTLS(l, "", "") }()
	fmt.Printf("Private preview: https://%s/ (username preview; trust the supplied certificate)\n", l.Addr())
	select {
	case err = <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = srv.Shutdown(shutdown)
		if err != nil {
			_ = srv.Close()
		}
		serveErr := <-done
		if errors.Is(serveErr, http.ErrServerClosed) {
			serveErr = nil
		}
		return errors.Join(err, serveErr)
	}
}
