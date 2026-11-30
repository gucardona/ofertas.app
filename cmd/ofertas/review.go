package main

import (
	"context"
	"errors"
	"os"
	"strings"

	"ofertas/internal/review"
)

// defaultInternalURL is where the internal listener answers when OFERTAS_INTERNAL_URL is not set.
const defaultInternalURL = "http://127.0.0.1:8101"

// runReview is `ofertas review`: one pass of the Claude review against the internal API, authenticated with
// OFERTAS_INTERNAL_TOKEN. exec runs the claude CLI; nil means the real one.
func runReview(ctx context.Context, args []string, getenv func(string) string, exec review.Exec) error {
	if len(args) > 0 {
		return errors.New("review takes no arguments")
	}
	token := strings.TrimSpace(getenv("OFERTAS_INTERNAL_TOKEN"))
	if token == "" {
		return errors.New("review: OFERTAS_INTERNAL_TOKEN is not set")
	}
	base := getenv("OFERTAS_INTERNAL_URL")
	if base == "" {
		base = defaultInternalURL
	}
	return review.Run(ctx, review.Options{BaseURL: base, Token: token, Exec: exec, Log: os.Stdout})
}

// reviewMain runs `ofertas review` with the process environment and returns its error.
func reviewMain(args []string) error {
	return runReview(context.Background(), args, os.Getenv, nil)
}
