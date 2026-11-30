package source

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// moneyPattern matches a Brazilian amount such as "R$ 1.149,00", "R$299,90" or
// "R$ 3.689". Group 1 is the integer part, group 2 the optional decimals.
var moneyPattern = regexp.MustCompile(`R\$[ \t\x{00A0}]*(\d{1,3}(?:\.\d{3})+|\d+)(?:,(\d{1,2}))?`)

var (
	// oldLabel matches the text before an amount that is the previous price.
	oldLabel = regexp.MustCompile(`(?i)(?:^|[|\n.!])[ \t]*de[ \t]*:?[ \t]*$`)
	// currentLabel matches the text before an amount that is the current price.
	currentLabel = regexp.MustCompile(`(?i)\bpor[ \t]*:?[ \t]*$`)
	// notPriceBefore matches the text before an amount that is not a price:
	// installments, gift vouchers and similar.
	notPriceBefore = regexp.MustCompile(`(?i)(?:\d[ \t]*x[ \t]*(?:de)?|\bou|presente de|vale|cashback|cupom de|desconto de|frete|ganhe|economize|abaixo do teto|acima de|a partir de|m[ií]nimo de?)[ \t]*:?[ \t]*$`)
	// installmentAfter matches the text after an amount that is not a price: an
	// installment total as in "R$ 5.541,18 (18x)" or a discount as in "R$ 10 OFF".
	installmentAfter = regexp.MustCompile(`(?i)^[ \t]*(?:\(\d+x|off\b)`)
	// couponPattern finds a coupon label followed by a code.
	couponPattern = regexp.MustCompile(`(?i)\bcupom[ \t]*:?[ \t]*([A-Za-z0-9_-]{3,})`)
	// priceInTitle marks where a title line turns into price text.
	priceInTitle = regexp.MustCompile(`(?i)\s+(?:de|por)\s*:?\s*R\$`)
)

// couponStopWords are words that follow "cupom" in prose and are not codes.
var couponStopWords = map[string]bool{
	"para": true, "com": true, "aqui": true, "valido": true, "valid": true,
	"desconto": true, "exclusivo": true, "ativo": true, "disponivel": true,
}

// noiseReplacer removes invisible characters that break line matching.
var noiseReplacer = strings.NewReplacer("\u200b", "", "\u00a0", " ", "\r", "")

// footerHosts are hosts of the channels' own footer links.
var footerHosts = map[string]bool{
	"t.me": true, "telegram.me": true, "telegram.org": true, "escolha.cc": true,
}

// ParsePrices extracts the current and the previous price, in cents, from deal
// text. A price it cannot find is 0. The previous price is dropped when it is
// not above the current one.
func ParsePrices(text string) (price, oldPrice int64) {
	text = noiseReplacer.Replace(text)

	var first int64
	for _, m := range moneyPattern.FindAllStringSubmatchIndex(text, -1) {
		dec := ""
		if m[4] >= 0 {
			dec = text[m[4]:m[5]]
		}
		cents := centsOf(text[m[2]:m[3]], dec)
		before, after := text[:m[0]], text[m[1]:]

		switch {
		case oldLabel.MatchString(before):
			if oldPrice == 0 {
				oldPrice = cents
			}
		case notPriceBefore.MatchString(before), installmentAfter.MatchString(after):
			continue
		case currentLabel.MatchString(before):
			if price == 0 {
				price = cents
			}
		case first == 0:
			first = cents
		}
	}
	if price == 0 {
		price = first
	}
	if oldPrice <= price {
		oldPrice = 0
	}
	return price, oldPrice
}

// centsOf converts an integer part such as "1.149" and decimals such as "5" or
// "50" into cents.
func centsOf(intPart, dec string) int64 {
	n, err := strconv.ParseInt(strings.ReplaceAll(intPart, ".", ""), 10, 64)
	if err != nil {
		return 0
	}
	n *= 100
	if dec == "" {
		return n
	}
	d, err := strconv.ParseInt(dec, 10, 64)
	if err != nil {
		return n
	}
	if len(dec) == 1 {
		d *= 10
	}
	return n + d
}

// ParseCoupon extracts a coupon code from deal text such as "Use o Cupom: X",
// "🔥 Use o cupom X" or "CUPOM: X". It returns "" when there is none.
func ParseCoupon(text string) string {
	text = noiseReplacer.Replace(text)
	for _, m := range couponPattern.FindAllStringSubmatch(text, -1) {
		if couponStopWords[strings.ToLower(m[1])] || !looksLikeCode(m[1]) {
			continue
		}
		return m[1]
	}
	return ""
}

// looksLikeCode reports whether s has the shape of a coupon code: it has a
// digit or no lower-case letter. This rejects words such as "Shopee" in "Cupom
// Shopee: R$ 10 OFF".
func looksLikeCode(s string) bool {
	return strings.ContainsAny(s, "0123456789") || s == strings.ToUpper(s)
}

// ParseTitle returns the first non-empty line without leading emoji or symbols
// and without the price text that follows the product name.
func ParseTitle(text string) string {
	for _, line := range strings.Split(noiseReplacer.Replace(text), "\n") {
		line = strings.TrimLeftFunc(line, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(`("[`, r)
		})
		if i := strings.Index(line, " | "); i >= 0 {
			line = line[:i]
		}
		if loc := priceInTitle.FindStringIndex(line); loc != nil {
			line = line[:loc[0]]
		}
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// line is one rendered line of a post with the links found on it.
type line struct {
	text  string
	links []string
}

// pickURL chooses the deal link: the first link on a line that starts with
// "Compre", an arrow or a cart, else the first link of the post. Relative
// links, non-http(s) links and the channels' footer links never qualify.
func pickURL(lines []line) string {
	var fallback string
	for _, l := range lines {
		link := firstUsable(l.links)
		if link == "" {
			continue
		}
		if fallback == "" {
			fallback = link
		}
		if startsLikeBuyLine(l.text) {
			return link
		}
	}
	return fallback
}

// startsLikeBuyLine reports whether a line introduces the buy link.
func startsLikeBuyLine(s string) bool {
	s = strings.TrimSpace(s)
	for _, p := range []string{"➡", "🛒"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return strings.HasPrefix(strings.ToLower(s), "compre")
}

// firstUsable returns the first absolute http(s) link that is not a footer link.
func firstUsable(links []string) string {
	for _, raw := range links {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		if footerHosts[strings.ToLower(u.Hostname())] {
			continue
		}
		return raw
	}
	return ""
}
