// Package privacy defines explicit, cookie-free request namespaces.
package privacy

import (
	"context"
	"strings"
)

type Mode string

const (
	Standard Mode = "standard"
	Private  Mode = "private"
	Strict   Mode = "strict"
)

func Modes() []Mode { return []Mode{Standard, Private, Strict} }

type contextKey struct{}

func WithMode(ctx context.Context, mode Mode) context.Context {
	return context.WithValue(ctx, contextKey{}, mode)
}

func FromContext(ctx context.Context) Mode {
	if mode, ok := ctx.Value(contextKey{}).(Mode); ok {
		return mode
	}
	return Standard
}

// Path accepts a trusted, root-relative application URL. It is intentionally
// not a general URL sanitizer; callers validate untrusted content separately.
func Path(mode Mode, local string) string {
	if mode == Private || mode == Strict {
		return "/" + string(mode) + local
	}
	return local
}

func Link(ctx context.Context, local string) string {
	return Path(FromContext(ctx), local)
}

func Split(path string) (Mode, string) {
	for _, mode := range []Mode{Private, Strict} {
		prefix := "/" + string(mode)
		if path == prefix {
			return mode, "/"
		}
		if strings.HasPrefix(path, prefix+"/") {
			return mode, strings.TrimPrefix(path, prefix)
		}
	}
	return Standard, path
}

// VariantKey retains the standard-profile artifact naming convention.
func VariantKey(mode Mode, profile string) string {
	if mode == Standard {
		return profile
	}
	return string(mode) + "-" + profile
}
