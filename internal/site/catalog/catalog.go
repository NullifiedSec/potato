// Package catalog keeps the existing build/runtime catalog helpers.
package catalog

import (
	"github.com/a-h/templ"
	"github.com/NullifiedSec/potato/internal/app"
	"github.com/NullifiedSec/potato/internal/application"
	"github.com/NullifiedSec/potato/internal/delivery"
	"github.com/NullifiedSec/potato/internal/privacy"
)

type Page = application.Page
type Mode = application.Mode

const (
	SSG    = application.SSG
	SSR    = application.SSR
	Hybrid = application.Hybrid
)

func Pages() []Page                                         { return app.Definition().Pages }
func Fragments() map[string]templ.Component                 { return app.Definition().Fragments }
func Validate(p []Page, f map[string]templ.Component) error { return application.Validate(p, f) }
func Artifact(id string, p delivery.Profile) string         { return application.Artifact(id, p) }
func PrivacyArtifact(id string, p delivery.Profile, m privacy.Mode) string {
	return application.PrivacyArtifact(id, p, m)
}
func FragmentArtifact(id string) string { return application.FragmentArtifact(id) }
