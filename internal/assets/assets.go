// Package assets defines shared source-backed stylesheet identities.
package assets

import (
	"crypto/sha256"
	"embed"
	"fmt"
)

//go:embed *.css
var source embed.FS

func Names() []string { return []string{"base.css", "enhanced.css"} }
func Bytes(name string) []byte {
	b, err := source.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return b
}

var urls = func() map[string]string {
	m := make(map[string]string)
	for _, name := range Names() {
		m[name] = fmt.Sprintf("/assets/%x/%s", sha256.Sum256(Bytes(name)), name)
	}
	return m
}()

func URL(name string) string { return urls[name] }
