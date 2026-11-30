// Package dedup resolves shortened deal links, derives a product key per store and stores each deal once, however
// many sources posted it.
package dedup

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var (
	// _asinRe finds the ASIN in an Amazon product path.
	_asinRe = regexp.MustCompile(`(?i)/(?:dp|gp/product)/([A-Z0-9]{10})(?:[/?]|$)`)
	// _meliRe finds a Mercado Livre item id such as MLB-123 or MLB123.
	_meliRe = regexp.MustCompile(`(?i)MLB-?(\d+)`)
	// _magaluRe finds the product code in a Magalu path such as /name/p/<code>/.
	_magaluRe = regexp.MustCompile(`/p/([A-Za-z0-9]+)(?:/|$)`)
	// _kabumRe finds the product id in a KaBuM! path.
	_kabumRe = regexp.MustCompile(`/produto/(\d+)`)
	// _shopeeRe finds the shop and item ids in a Shopee path such as name-i.<shop>.<item>.
	_shopeeRe = regexp.MustCompile(`i\.(\d+)\.(\d+)`)
)

// hostIs reports whether host is domain or one of its subdomains.
func hostIs(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

// ProductKey returns a key that identifies the product behind a resolved URL, and the store's display name. URLs of
// stores it does not know, or without a recognizable product id, get a key from the host and path, and the host as
// store.
func ProductKey(finalURL string) (key, store string) {
	u, err := url.Parse(finalURL)
	if err != nil || u.Hostname() == "" {
		return "url:" + finalURL, ""
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	switch {
	case hostIs(host, "amazon.com.br"):
		if m := _asinRe.FindStringSubmatch(u.Path); m != nil {
			return "amazon:" + strings.ToUpper(m[1]), "Amazon"
		}
	case hostIs(host, "mercadolivre.com.br"), strings.Contains(host, "mercadolibre."):
		if id := meliID(u); id != "" {
			return "meli:MLB" + id, "Mercado Livre"
		}
	case hostIs(host, "magazineluiza.com.br"), hostIs(host, "magalu.com"):
		if m := _magaluRe.FindStringSubmatch(u.Path); m != nil {
			return "magalu:" + m[1], "Magalu"
		}
	case hostIs(host, "kabum.com.br"):
		if m := _kabumRe.FindStringSubmatch(u.Path); m != nil {
			return "kabum:" + m[1], "KaBuM!"
		}
	case hostIs(host, "shopee.com.br"):
		if m := _shopeeRe.FindStringSubmatch(u.Path); m != nil {
			return "shopee:" + m[1] + "." + m[2], "Shopee"
		}
	}
	return "url:" + host + strings.TrimRight(u.Path, "/"), host
}

// meliID returns the digits of the MLB item id found in the path or in the item_id and wid query values.
func meliID(u *url.URL) string {
	if m := _meliRe.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	q := u.Query()
	for _, name := range []string{"item_id", "wid"} {
		if m := _meliRe.FindStringSubmatch(q.Get(name)); m != nil {
			return m[1]
		}
	}
	return ""
}

// _accents maps the accented letters of Portuguese (and common neighbors) to their plain form.
var _accents = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a",
	"é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i",
	"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u",
	"ç", "c", "ñ", "n",
)

// TitleKey returns the fallback key for a deal whose link could not be resolved: the title lowercased, without
// accents, with every run of non-alphanumeric characters collapsed to one space, plus the price in cents.
func TitleKey(title string, price int64) string {
	words := strings.FieldsFunc(_accents.Replace(strings.ToLower(title)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	return "title:" + strings.Join(words, " ") + "|" + strconv.FormatInt(price, 10)
}
