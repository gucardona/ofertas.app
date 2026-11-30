package source

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"net/http"

	xhtml "golang.org/x/net/html"
)

// maxTelegramPages is the most pages one Telegram fetch reads.
const maxTelegramPages = 10

// Telegram reads the public web preview of a Telegram channel.
type Telegram struct {
	// Handle is the channel handle, without "@".
	Handle string
	// BaseURL is the Telegram web origin, normally "https://t.me".
	BaseURL string
	// Client does the requests; it carries the timeout.
	Client *http.Client
}

// Fetch returns the channel posts newer than lastPostID, oldest first. It reads
// the newest page and, while the oldest id on a page is still above lastPostID,
// the page before it, up to ten pages. With an empty lastPostID it reads one
// page. It stops early when a page does not go further back than the last one.
func (t *Telegram) Fetch(ctx context.Context, lastPostID string) ([]Post, error) {
	if !ValidHandle(t.Handle) {
		return nil, fmt.Errorf("source: invalid telegram handle %q", t.Handle)
	}
	var last int64
	if lastPostID != "" {
		var err error
		if last, err = strconv.ParseInt(lastPostID, 10, 64); err != nil {
			return nil, fmt.Errorf("source: invalid last post id %q: %w", lastPostID, err)
		}
	}
	maxPages := 1
	if last > 0 {
		maxPages = maxTelegramPages
	}

	base := strings.TrimRight(t.BaseURL, "/") + "/s/" + t.Handle
	next := base
	byID := make(map[int64]Post)
	prevOldest := int64(1<<63 - 1)

	for range maxPages {
		body, err := get(ctx, t.Client, next)
		if err != nil {
			return nil, err
		}
		page, oldest, err := parseTelegramPage(body)
		if err != nil {
			return nil, err
		}
		if oldest == 0 || oldest >= prevOldest {
			break
		}
		for id, p := range page {
			if id > last {
				byID[id] = p
			}
		}
		if oldest <= last {
			break
		}
		prevOldest = oldest
		next = base + "?before=" + url.QueryEscape(strconv.FormatInt(oldest, 10))
	}

	keys := make([]int64, 0, len(byID))
	for id := range byID {
		keys = append(keys, id)
	}
	slices.Sort(keys)
	posts := make([]Post, 0, len(keys))
	for _, id := range keys {
		posts = append(posts, byID[id])
	}
	return posts, nil
}

// parseTelegramPage parses a channel preview page. It returns the posts that
// have text keyed by message id, and the lowest message id on the page (0 when
// the page has no messages). Messages without text, such as photo-only posts,
// count for the lowest id but are not returned.
func parseTelegramPage(body []byte) (posts map[int64]Post, oldest int64, err error) {
	doc, err := xhtml.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, 0, fmt.Errorf("source: parse telegram page: %w", err)
	}

	posts = make(map[int64]Post)
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode {
			if ref := attr(n, "data-post"); ref != "" && hasClass(n, "tgme_widget_message") {
				id, ok := messageID(ref)
				if !ok {
					return
				}
				if oldest == 0 || id < oldest {
					oldest = id
				}
				if p, ok := parseMessage(n, id); ok {
					posts[id] = p
				}
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return posts, oldest, nil
}

// messageID returns the numeric id of a data-post value such as "handle/123".
func messageID(ref string) (int64, bool) {
	_, idPart, ok := strings.Cut(ref, "/")
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(idPart, 10, 64)
	return id, err == nil && id > 0
}

// parseMessage builds a Post from one message element. It reports false when
// the message has no text.
func parseMessage(msg *xhtml.Node, id int64) (Post, bool) {
	textNode := find(msg, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && hasClass(n, "js-message_text")
	})
	if textNode == nil {
		return Post{}, false
	}
	lines := renderLines(textNode)
	if len(lines) == 0 {
		return Post{}, false
	}

	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = l.text
	}
	text := strings.Join(texts, "\n")
	price, oldPrice := ParsePrices(text)

	p := Post{
		PostID:   strconv.FormatInt(id, 10),
		Text:     text,
		Title:    ParseTitle(text),
		Price:    price,
		OldPrice: oldPrice,
		Coupon:   ParseCoupon(text),
		URL:      pickURL(lines),
	}
	if photo := find(msg, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && hasClass(n, "tgme_widget_message_photo_wrap")
	}); photo != nil {
		p.Image = ImageURL(backgroundImage(attr(photo, "style")))
	}
	if tm := find(msg, func(n *xhtml.Node) bool { return n.Type == xhtml.ElementNode && n.Data == "time" }); tm != nil {
		if at, err := time.Parse(time.RFC3339, attr(tm, "datetime")); err == nil {
			p.PostedAt = at.UTC()
		}
	}
	return p, true
}

// renderLines flattens a message text element into trimmed non-empty lines.
// <br> ends a line and a link's href is recorded on the line it appears in.
// Telegram escapes ampersands twice in some hrefs, so each href is unescaped
// once more.
func renderLines(root *xhtml.Node) []line {
	var (
		lines []line
		cur   strings.Builder
		links []string
	)
	flush := func() {
		text := strings.TrimSpace(noiseReplacer.Replace(cur.String()))
		if text != "" {
			lines = append(lines, line{text: text, links: links})
		}
		cur.Reset()
		links = nil
	}

	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		switch {
		case n.Type == xhtml.TextNode:
			cur.WriteString(n.Data)
		case n.Type == xhtml.ElementNode && n.Data == "br":
			flush()
		case n.Type == xhtml.ElementNode && n.Data == "a":
			if href := attr(n, "href"); href != "" {
				links = append(links, html.UnescapeString(href))
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		walk(c)
	}
	flush()
	return lines
}

// attr returns the value of attribute key on n, or "".
func attr(n *xhtml.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// hasClass reports whether n has class in its class attribute.
func hasClass(n *xhtml.Node, class string) bool {
	return slices.Contains(strings.Fields(attr(n, "class")), class)
}

// find returns the first node under n, in document order, that match accepts.
func find(n *xhtml.Node, match func(*xhtml.Node) bool) *xhtml.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if match(c) {
			return c
		}
		if got := find(c, match); got != nil {
			return got
		}
	}
	return nil
}

// _backgroundImage finds the URL in a style attribute's background-image:url('...').
var _backgroundImage = regexp.MustCompile(`background-image:\s*url\(['"]?([^'")]+)['"]?\)`)

// backgroundImage returns the background-image URL of a style attribute, or "".
func backgroundImage(style string) string {
	if m := _backgroundImage.FindStringSubmatch(style); m != nil {
		return m[1]
	}
	return ""
}
