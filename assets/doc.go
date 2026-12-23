// Package assets builds a fingerprinted static bundle from an fs.FS and
// serves those files over HTTP.
//
// Construct a Bundle from embed.FS, os.DirFS, or any other fs.FS. New walks
// regular files, hashes each body with SHA-256, and assigns a deterministic
// URL under a prefix (default "/assets/"):
//
//	app.css -> /assets/app.<short-hash>.css
//
// Views can embed those URLs with URL, Lookup, or Hash. Handler serves only
// the registered fingerprinted paths. Unknown paths, unhashed names,
// traversal, and null bytes return 404 unless unhashed serving is enabled.
// Successful GET and HEAD responses use immutable cache headers, a strong
// ETag, nosniff, and a detected Content-Type. Other methods return 405.
//
// Optional gzip precompression stores smaller compressed bodies in memory
// and serves them when the client accepts gzip. Identity and gzip
// representations use distinct strong ETags.
//
// The reference site engine keeps its own stylesheet identities under
// internal/assets. This package is the public serving API for external
// applications. It uses the standard library only.
package assets
