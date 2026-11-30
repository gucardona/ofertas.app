package main

import (
	"context"
	"errors"
	"os"

	"ofertas/internal/review"
)

// defaultInternalURL is where the internal listener answers when OFERTAS_INTERNAL_URL is not set.
const defaultInternalURL = "http://127.0.0.1:8101"

// runReview is `ofertas review`: one pass of the Claude review against the internal API. exec runs the claude
// CLI; nil means the real one.
func runReview(ctx context.Context, args []string, getenv func(string) string, home string, exec review.Exec) error {
	if len(args) > 0 {
		return errors.New("review takes no arguments")
	}
	token, err := review.ReadToken(getenv, home)
	if err != nil {
		return err
	}
	base := getenv("OFERTAS_INTERNAL_URL")
	if base == "" {
		base = defaultInternalURL
	}
	return review.Run(ctx, review.Options{BaseURL: base, Token: token, Exec: exec})
}

// reviewMain runs `ofertas review` with the process environment and returns its error.
func reviewMain(args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return runReview(context.Background(), args, os.Getenv, home, nil)
}
