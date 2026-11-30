package notify

import (
	"bytes"
	"errors"
	"fmt"
	htmltemplate "html/template"
	texttemplate "text/template"
)

// ErrNoDeals is returned by Render when the digest has no deals, because
// nothing should be sent then.
var ErrNoDeals = errors.New("notify: digest has no deals")

// DigestTopic is one section of the digest: a topic and its deals.
type DigestTopic struct {
	Name  string
	Deals []Deal
}

// DigestData is everything needed to render the daily digest.
type DigestData struct {
	// SettingsURL is the link to the app's Settings page, shown in the footer.
	SettingsURL string
	Topics      []DigestTopic
}

// digestFuncs are the helpers shared by both digest templates.
var digestFuncs = map[string]any{
	"brl":  FormatBRL,
	"safe": safeURL,
}

// digestHTML is the HTML part of the digest. html/template escapes every
// value; links go through safe so only http and https are rendered.
const digestHTML = `<!doctype html>
<html lang="pt-BR"><body style="font-family:sans-serif;color:#1a1a1a">
<h1 style="font-size:20px">Ofertas de hoje</h1>
{{range .Topics}}{{if .Deals}}<h2 style="font-size:16px">{{.Name}}</h2>
<ul>
{{range .Deals}}<li style="margin-bottom:12px"><strong>{{.Title}}</strong><br>
{{if .PriceCents}}{{brl .PriceCents}}{{else}}Sem preço{{end}}{{if .OldPriceCents}} (antes <s>{{brl .OldPriceCents}}</s>){{end}}{{if .Store}} · {{.Store}}{{end}}
{{if .Coupon}}<br>Cupom {{.Coupon}}{{end}}{{with safe .URL}}<br><a href="{{.}}">Ver oferta</a>{{end}}</li>
{{end}}</ul>
{{end}}{{end}}{{with safe .SettingsURL}}<p style="font-size:12px"><a href="{{.}}">Ajustar o resumo diário</a></p>
{{end}}</body></html>
`

// digestText is the plain-text part of the digest.
const digestText = `Ofertas de hoje
{{range .Topics}}{{if .Deals}}
{{.Name}}
{{range .Deals}}
- {{.Title}}
  {{if .PriceCents}}{{brl .PriceCents}}{{else}}Sem preço{{end}}{{if .OldPriceCents}} (antes {{brl .OldPriceCents}}){{end}}{{if .Store}} · {{.Store}}{{end}}
{{if .Coupon}}  Cupom {{.Coupon}}
{{end}}{{with safe .URL}}  {{.}}
{{end}}{{end}}{{end}}{{end}}{{with safe .SettingsURL}}
Ajustar o resumo diário: {{.}}
{{end}}`

// digestHTMLTmpl and digestTextTmpl are the parsed templates.
var (
	digestHTMLTmpl = htmltemplate.Must(htmltemplate.New("digest.html").Funcs(digestFuncs).Parse(digestHTML))
	digestTextTmpl = texttemplate.Must(texttemplate.New("digest.txt").Funcs(digestFuncs).Parse(digestText))
)

// Render builds the digest subject and its HTML and plain-text bodies. The
// subject is fixed apart from the counts and never contains deal text. It
// returns ErrNoDeals when there is nothing to send.
func Render(d DigestData) (subject, htmlBody, textBody string, err error) {
	deals, topics := 0, 0
	for _, t := range d.Topics {
		if len(t.Deals) > 0 {
			topics++
			deals += len(t.Deals)
		}
	}
	if deals == 0 {
		return "", "", "", ErrNoDeals
	}
	subject = fmt.Sprintf("Ofertas de hoje: %s em %s",
		plural(deals, "oferta", "ofertas"), plural(topics, "tópico", "tópicos"))

	var h, t bytes.Buffer
	if err := digestHTMLTmpl.Execute(&h, d); err != nil {
		return "", "", "", fmt.Errorf("render digest html: %w", err)
	}
	if err := digestTextTmpl.Execute(&t, d); err != nil {
		return "", "", "", fmt.Errorf("render digest text: %w", err)
	}
	return subject, h.String(), t.String(), nil
}

// plural returns n with the singular or plural noun, pt-BR style.
func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}
