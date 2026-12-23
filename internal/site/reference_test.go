package site

import (
	"github.com/NullifiedSec/potato/internal/app"
	"github.com/NullifiedSec/potato/internal/application"
)

// testApp is the built-in reference definition used by engine tests.
func testApp() application.Definition { return app.Definition() }
