package api

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"

	"github.com/NullifiedSec/potato/internal/privacy"
	"github.com/NullifiedSec/potato/internal/routing"
	"strings"
)

// Scalar is optional and never embedded in the main binary. It is enabled
// only by explicit local developer configuration with a pinned file digest.
func LoadScalar(path, digest string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 8<<20 {
		return nil, fmt.Errorf("invalid Scalar bundle")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 8<<20+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > 8<<20 || fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		return nil, fmt.Errorf("Scalar bundle checksum mismatch")
	}
	return data, nil
}

const docsHTML = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Native engine API reference</title></head><body><noscript><p>Interactive reference requires JavaScript. <a href="/api/v1/openapi.json">Raw OpenAPI JSON</a>.</p></noscript><div id="app"></div><script src="/api/v1/docs/scalar.js"></script><script src="/api/v1/docs/init.js"></script></body></html>`
const docsInit = `Scalar.createApiReference('#app', {url:'/api/v1/openapi.json',telemetry:false,agent:{disabled:true},persistAuth:false,persistSelectedClient:false,hideClientButton:true,hideTestRequestButton:true,showDeveloperTools:'never',proxyUrl:'',withDefaultFonts:false});`

func registerDocs(mux *routing.Registry, h *handler, js []byte) {
	if len(js) == 0 {
		return
	}
	for path, body := range map[string][]byte{"/docs": []byte(docsHTML), "/docs/init.js": []byte(docsInit), "/docs/scalar.js": js} {
		mux.Must(routing.Contract{ID: "api." + strings.ReplaceAll(strings.TrimPrefix(path, "/"), "/", "."), Pattern: Prefix + path, Kind: routing.Docs, Cache: routing.NoStore, Scope: routing.StandardOnly}, func(w http.ResponseWriter, r *http.Request) {
			if privacy.FromContext(r.Context()) != privacy.Standard {
				WriteProblem(w, r, 404, "Endpoint not found.")
				return
			}
			h.dispatch(w, r, nil, func() {
				// Only this opt-in document may run same-origin scripts. No external
				// connections, fonts, remote styles, frames, forms, or telemetry proxy.
				kind := "text/javascript; charset=utf-8"
				if path == "/docs" {
					kind = "text/html; charset=utf-8"
					w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
				}
				w.Header().Set("Content-Type", kind)
				w.Header().Set("Content-Length", strconv.Itoa(len(body)))
				if r.Method != http.MethodHead {
					_, _ = w.Write(body)
				}
			})
		})
	}
}
