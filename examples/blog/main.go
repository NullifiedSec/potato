package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/NullifiedSec/potato"
	"github.com/NullifiedSec/potato/assets"
	"github.com/NullifiedSec/potato/content"
	"github.com/NullifiedSec/potato/delivery"
	"github.com/NullifiedSec/potato/ssg"
	"github.com/a-h/templ"
)

//go:embed posts/*.md
var postFiles embed.FS

//go:embed assets
var assetFiles embed.FS

type blog struct {
	posts  *content.Collection
	assets *assets.Bundle
	cssURL string
}

type postJSON struct {
	Slug    string   `json:"slug"`
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Date    string   `json:"date"`
	Tags    []string `json:"tags"`
}

func main() {
	exportDir := flag.String("export-dir", "", "write packed HTML and gzip sidecars to this directory and exit")
	flag.Parse()

	site, err := loadBlog()
	if err != nil {
		log.Fatal(err)
	}
	if *exportDir != "" {
		if err := site.export(*exportDir); err != nil {
			log.Fatal(err)
		}
		return
	}

	app, err := newApp()
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := app.ListenAndServe(ctx); err != nil {
		log.Fatal(err)
	}
}

func newApp() (*potato.App, error) {
	site, err := loadBlog()
	if err != nil {
		return nil, err
	}
	cfg := potato.DefaultConfig()
	if listen := os.Getenv("POTATO_LISTEN"); listen != "" {
		cfg.Listen = listen
	}
	app, err := potato.New(cfg)
	if err != nil {
		return nil, err
	}
	if err := app.Use(potato.RequestID(), potato.Recover(nil), potato.AccessLog(nil), potato.Compress()); err != nil {
		return nil, err
	}
	if err := app.Page(potato.Page{
		ID:      "index",
		Pattern: "/",
		Render: func(_ *http.Request, _ delivery.Profile) templ.Component {
			return Index(site.posts.List(), site.cssURL)
		},
	}); err != nil {
		return nil, err
	}
	if err := app.Handle(potato.Route{
		ID:      "post",
		Method:  http.MethodGet,
		Pattern: "/posts/{slug}",
		Handler: site.servePost,
	}); err != nil {
		return nil, err
	}
	if err := app.Handle(potato.Route{
		ID:      "api-posts",
		Method:  http.MethodGet,
		Pattern: "/api/posts",
		Handler: site.serveAPI,
	}); err != nil {
		return nil, err
	}
	if err := app.Handle(potato.Route{
		ID:      "assets",
		Method:  http.MethodGet,
		Pattern: "/assets/{path...}",
		Handler: site.assets.Handler().ServeHTTP,
	}); err != nil {
		return nil, err
	}
	return app, nil
}

func loadBlog() (*blog, error) {
	posts, err := content.LoadFS(postFiles)
	if err != nil {
		return nil, err
	}
	bundle, err := assets.New(assetFiles, assets.WithSubDir("assets"))
	if err != nil {
		return nil, err
	}
	cssURL := bundle.URL("style.css")
	if cssURL == "" {
		return nil, fmt.Errorf("missing fingerprinted stylesheet")
	}
	return &blog{posts: posts, assets: bundle, cssURL: cssURL}, nil
}

func (b *blog) servePost(w http.ResponseWriter, r *http.Request) {
	doc, ok := b.posts.BySlug(r.PathValue("slug"))
	if !ok {
		potato.WriteError(w, r, potato.NotFound("post not found"))
		return
	}
	writeHTML(w, r, Post(doc, b.cssURL))
}

func (b *blog) serveAPI(w http.ResponseWriter, r *http.Request) {
	docs := b.posts.List()
	out := make([]postJSON, 0, len(docs))
	for _, doc := range docs {
		item := postJSON{
			Slug:    doc.Slug,
			Title:   doc.Title,
			Summary: doc.Summary,
			Tags:    doc.Tags,
		}
		if !doc.Date.IsZero() {
			item.Date = doc.Date.Format("2006-01-02")
		}
		out = append(out, item)
	}
	body, err := json.Marshal(out)
	if err != nil {
		potato.WriteError(w, r, potato.InternalError())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(body)
}

func (b *blog) export(dir string) error {
	site := ssg.New()
	if err := site.Page("/", Index(b.posts.List(), b.cssURL)); err != nil {
		return err
	}
	for _, doc := range b.posts.List() {
		if err := site.Page("/posts/"+doc.Slug, Post(doc, b.cssURL)); err != nil {
			return err
		}
	}
	packed, err := site.Build(context.Background())
	if err != nil {
		return err
	}
	return packed.WriteDir(dir)
}

func writeHTML(w http.ResponseWriter, r *http.Request, c templ.Component) {
	var buf bytes.Buffer
	if err := c.Render(r.Context(), &buf); err != nil {
		potato.WriteError(w, r, potato.InternalError())
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = io.Copy(w, &buf)
}
