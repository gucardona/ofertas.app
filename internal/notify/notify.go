// Package notify delivers deal alerts: ntfy pushes for urgent topics and the
// daily e-mail digest. It has no knowledge of the database; callers hand it
// plain values.
package notify

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Deal is the part of a deal that notifications show. Prices are in cents and
// zero means unknown.
type Deal struct {
	Title         string
	Store         string
	URL           string
	PriceCents    int64
	OldPriceCents int64
	Coupon        string
	// ImageURL is the product photo; empty when none. Only https URLs are rendered.
	ImageURL string
	// Source is the name of the source that first posted the deal; empty when unknown.
	Source string
}

// Topic is the part of a topic that notifications show. MaxPriceCents is zero
// when the topic has no ceiling.
type Topic struct {
	Name          string
	MaxPriceCents int64
}

// FormatBRL formats cents as Brazilian reais, for example "R$ 1.149,00".
func FormatBRL(cents int64) string {
	sign := ""
	if cents < 0 {
		sign = "-"
		cents = -cents
	}
	whole := strconv.FormatInt(cents/100, 10)
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	return fmt.Sprintf("%sR$ %s,%02d", sign, b.String(), cents%100)
}

// safeURL returns raw when it is an absolute http or https URL and the empty
// string otherwise, so scraped links never reach a message with another
// scheme.
func safeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return raw
}
