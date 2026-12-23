package main

import (
	"context"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/NullifiedSec/potato"
	"github.com/NullifiedSec/potato/delivery"
	"github.com/a-h/templ"
)

func main() {
	cfg := potato.DefaultConfig()
	if listen := os.Getenv("POTATO_LISTEN"); listen != "" {
		cfg.Listen = listen
	}
	app, err := potato.New(cfg)
	if err != nil {
		log.Fatal(err)
	}
	if err := app.Page(potato.Page{
		ID:      "hello",
		Pattern: "/hello/{name}",
		Render: func(r *http.Request, _ delivery.Profile) templ.Component {
			return Hello(r.PathValue("name"))
		},
	}); err != nil {
		log.Fatal(err)
	}
	if err := app.Handle(potato.Route{
		ID:      "echo",
		Method:  http.MethodPost,
		Pattern: "/echo/{name}",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, cfg.MaxBodyBytes))
			if err != nil {
				http.Error(w, "invalid body", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte(r.PathValue("name") + ":" + string(body)))
		},
	}); err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := app.ListenAndServe(ctx); err != nil {
		log.Fatal(err)
	}
}
