package main

import (
	"context"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/NullifiedSec/potato"
	"github.com/NullifiedSec/potato/delivery"
	"github.com/a-h/templ"
)

type echoRequest struct {
	Message string `json:"message"`
}

func main() {
	cfg := potato.DefaultConfig()
	if listen := os.Getenv("POTATO_LISTEN"); listen != "" {
		cfg.Listen = listen
	}
	app, err := potato.New(cfg)
	if err != nil {
		log.Fatal(err)
	}
	if err := app.Use(potato.RequestID(), potato.Recover(nil), potato.AccessLog(nil)); err != nil {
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
			body, err := potato.DecodeJSON[echoRequest](r, cfg.MaxBodyBytes)
			if err != nil {
				potato.WriteError(w, r, err)
				return
			}
			if strings.TrimSpace(body.Message) == "" {
				potato.WriteError(w, r, potato.ValidationErrors{}.Add("message", "required"))
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, r.PathValue("name")+":"+body.Message)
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
