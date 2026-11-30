package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// pushTimeout is the time limit of one push request made with the default HTTP client.
const pushTimeout = 10 * time.Second

// maxPushTitle is the longest deal title, in characters, shown in a push.
const maxPushTitle = 80

// Push is one notification to publish. Click and AppURL are only sent when
// they are http or https URLs.
type Push struct {
	Title   string
	Message string
	Click   string
	AppURL  string
	Tags    []string
}

// PushFor builds the push for a deal that matched an urgent topic. appURL is
// where the "Abrir no app" button leads.
func PushFor(d Deal, t Topic, appURL string) Push {
	price := "Sem preço"
	if d.PriceCents > 0 {
		price = FormatBRL(d.PriceCents)
	}

	where := "no tópico " + t.Name
	if t.MaxPriceCents > 0 && d.PriceCents > 0 && d.PriceCents < t.MaxPriceCents {
		diff := strings.TrimSuffix(FormatBRL(t.MaxPriceCents-d.PriceCents), ",00")
		where = diff + " abaixo do teto de " + t.Name
	}
	lines := []string{where}
	if d.Store != "" {
		lines[0] = d.Store + " · " + where
	}
	if d.Coupon != "" {
		lines = append(lines, "Cupom "+d.Coupon)
	}

	return Push{
		Title:   cut(d.Title, maxPushTitle) + " · " + price,
		Message: strings.Join(lines, "\n"),
		Click:   d.URL,
		AppURL:  appURL,
		Tags:    []string{"shopping_cart"},
	}
}

// cut shortens s to at most n characters, ending with an ellipsis when it
// had to cut.
func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// Ntfy publishes pushes to an ntfy server. Topic acts as a password and is
// never logged or put in an error.
type Ntfy struct {
	// Server is the base URL of the ntfy server, for example https://ntfy.sh.
	Server string
	// Topic is the secret topic name.
	Topic string
	// Client is the HTTP client to use; nil means a client with a 10 second timeout.
	Client *http.Client
}

// ntfyAction is a button attached to a push.
type ntfyAction struct {
	Action string `json:"action"`
	Label  string `json:"label"`
	URL    string `json:"url"`
}

// ntfyMessage is the JSON body published to the server root.
type ntfyMessage struct {
	Topic   string       `json:"topic"`
	Title   string       `json:"title,omitempty"`
	Message string       `json:"message"`
	Click   string       `json:"click,omitempty"`
	Tags    []string     `json:"tags,omitempty"`
	Actions []ntfyAction `json:"actions,omitempty"`
}

// Send publishes p. Errors never include the topic.
func (n Ntfy) Send(ctx context.Context, p Push) error {
	msg := ntfyMessage{
		Topic:   n.Topic,
		Title:   p.Title,
		Message: p.Message,
		Click:   safeURL(p.Click),
		Tags:    p.Tags,
	}
	if u := safeURL(p.AppURL); u != "" {
		msg.Actions = []ntfyAction{{Action: "view", Label: "Abrir no app", URL: u}}
	}
	body, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("encode push: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.Server, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build push request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := n.client().Do(req)
	if err != nil {
		return fmt.Errorf("publish push: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("publish push: server answered %d", resp.StatusCode)
	}
	return nil
}

// client returns the HTTP client to use.
func (n Ntfy) client() *http.Client {
	if n.Client != nil {
		return n.Client
	}
	return &http.Client{Timeout: pushTimeout}
}
