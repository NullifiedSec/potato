// Package ssg pre-renders static HTML once and serves the packed bytes.
//
// External applications register literal routes, call [Site.Build], then
// serve the immutable [Bundle] or export it with [Bundle.WriteDir]. Request
// handling never re-renders templ. Packed entries keep identity HTML, a
// gzip representation, a strong SHA-256 ETag, and Content-Type
// text/html; charset=utf-8.
//
// Routes must be canonical absolute paths. Registration and build reject
// missing leading slashes, parent segments, query strings, fragments,
// duplicates, and nil components.
//
//	site := ssg.New()
//	if err := site.Page("/", Home()); err != nil {
//		log.Fatal(err)
//	}
//	bundle, err := site.Build(ctx)
//	if err != nil {
//		log.Fatal(err)
//	}
//	http.Handle("/", bundle.Handler())
//
// [Bundle.Handler] answers GET and HEAD, honors If-None-Match with 304,
// negotiates gzip through Accept-Encoding, and sets Vary: Accept-Encoding.
// The default Cache-Control is public, max-age=0, must-revalidate.
package ssg
