// Package match decides whether a deal title and price satisfy a topic.
package match

import (
	"strings"
	"unicode"
)

// Verdict is the outcome of matching a deal against a topic.
type Verdict string

// The possible verdicts.
const (
	// Yes means the deal satisfies the topic.
	Yes Verdict = "yes"
	// Maybe means the deal is close enough to be reviewed by Claude.
	Maybe Verdict = "maybe"
	// No means the deal does not satisfy the topic.
	No Verdict = "no"
)

// Topic holds the matching rules of a topic. Prices are in cents and a
// MaxPrice of zero means there is no ceiling. A MinPrice of zero means there
// is no floor.
type Topic struct {
	All      []string
	Any      []string
	None     []string
	MaxPrice int64
	MinPrice int64
}

// accents maps the accented letters of Portuguese (and common neighbours) to
// their plain form.
var accents = map[rune]rune{
	'á': 'a', 'à': 'a', 'â': 'a', 'ã': 'a', 'ä': 'a',
	'é': 'e', 'è': 'e', 'ê': 'e', 'ë': 'e',
	'í': 'i', 'ì': 'i', 'î': 'i', 'ï': 'i',
	'ó': 'o', 'ò': 'o', 'ô': 'o', 'õ': 'o', 'ö': 'o',
	'ú': 'u', 'ù': 'u', 'û': 'u', 'ü': 'u',
	'ç': 'c', 'ñ': 'n',
}

// Normalize lowercases s, removes accents and returns its words joined by
// single spaces. Anything that is not a letter or digit separates words.
func Normalize(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		if p, ok := accents[r]; ok {
			r = p
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Match returns the verdict of topic t for a deal with the given title and
// price in cents (zero means unknown). A known price below the minimum is a
// "no"; an unknown price is not ruled out by it, but only a known one makes a
// "yes" when the topic has a minimum, so the rest is left to review.
func Match(t Topic, title string, price int64) Verdict {
	padded := " " + Normalize(title) + " "
	if hits(padded, terms(t.None)) > 0 {
		return No
	}
	all := terms(t.All)
	anyTerms := terms(t.Any)
	if len(all) == 0 && len(anyTerms) == 0 {
		return No
	}

	allHit := hits(padded, all)
	allOK := allHit == len(all)
	anyOK := len(anyTerms) == 0 || hits(padded, anyTerms) > 0

	if price > 0 && price < t.MinPrice {
		return No // a price under the minimum rules the deal out whatever the title says
	}
	if allOK && anyOK {
		switch {
		case t.MaxPrice == 0 && t.MinPrice == 0, price > 0 && (t.MaxPrice == 0 || price <= t.MaxPrice):
			return Yes
		case price == 0:
			return Maybe
		default:
			return No
		}
	}
	if !allOK && 2*allHit >= len(all) {
		if t.MaxPrice > 0 && price > t.MaxPrice {
			return No // a price over the ceiling rules the deal out whatever Claude might think of the title
		}
		return Maybe
	}
	return No
}

// terms returns the normalized, non-empty terms.
func terms(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if n := Normalize(s); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// hits counts how many of the normalized terms appear as whole words or
// phrases in padded, a normalized title wrapped in spaces.
func hits(padded string, normalized []string) int {
	n := 0
	for _, s := range normalized {
		if strings.Contains(padded, " "+s+" ") {
			n++
		}
	}
	return n
}
