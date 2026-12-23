// Package privacy defines explicit, cookie-free request namespaces.
package privacy

import (
	"context"

	internal "github.com/NullifiedSec/potato/internal/privacy"
)

type Mode = internal.Mode

const (
	Standard = internal.Standard
	Private  = internal.Private
	Strict   = internal.Strict
)

func Modes() []Mode { return internal.Modes() }

func WithMode(ctx context.Context, mode Mode) context.Context {
	return internal.WithMode(ctx, mode)
}

func FromContext(ctx context.Context) Mode { return internal.FromContext(ctx) }

func Path(mode Mode, local string) string { return internal.Path(mode, local) }

func Link(ctx context.Context, local string) string { return internal.Link(ctx, local) }

func Split(path string) (Mode, string) { return internal.Split(path) }

func VariantKey(mode Mode, profile string) string { return internal.VariantKey(mode, profile) }
