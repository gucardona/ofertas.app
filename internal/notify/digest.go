package notify

import (
	"bytes"
	"errors"
	"fmt"
	htmltemplate "html/template"
	"net/url"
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
	"brl":      FormatBRL,
	"safe":     safeURL,
	"img":      httpsURL,
	"discount": discount,
	"count":    countDeals,
}

// discount returns the discount of price over old in whole percent, rounded down; 0 when either is unknown or the
// discount is under 1%.
func discount(price, old int64) int {
	if price <= 0 || old <= price {
		return 0
	}
	return int((old - price) * 100 / old)
}

// countDeals returns how many deals the topics hold, for the preview line.
func countDeals(topics []DigestTopic) int {
	n := 0
	for _, t := range topics {
		n += len(t.Deals)
	}
	return n
}

// httpsURL returns raw when it is an absolute https URL, and "" otherwise. Images in the digest are https only.
func httpsURL(raw string) string {
	if u, err := url.Parse(raw); err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return raw
}

// digestHTML is the HTML part of the digest, in the app's colors (tokens.css, light theme). E-mail clients ignore
// most CSS, so the layout is tables with inline styles. html/template escapes every value; links go through safe
// (http and https only) and images through img (https only).
const digestHTML = `<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light"><title>Ofertas de hoje</title></head>
<body style="margin:0;padding:0;background:#F2F3F4;font-family:-apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#14181B">
<div style="display:none;max-height:0;overflow:hidden;opacity:0">{{$n := count .Topics}}{{if eq $n 1}}1 oferta combinou com seus tópicos hoje{{else}}{{$n}} ofertas combinaram com seus tópicos hoje{{end}}</div>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#F2F3F4"><tr><td align="center" style="padding:24px 12px">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:600px">
<tr><td style="padding:4px 4px 20px">
  <div style="font-size:24px;font-weight:800;letter-spacing:-0.5px;color:#14181B">ofertas</div>
  <div style="font-size:15px;color:#5E696F;padding-top:4px">O que combinou com seus tópicos hoje</div>
</td></tr>
{{range .Topics}}{{if .Deals}}
<tr><td style="padding:16px 4px 8px;font-size:13px;font-weight:700;letter-spacing:0.6px;text-transform:uppercase;color:#5E696F">{{.Name}}</td></tr>
{{range .Deals}}
<tr><td style="padding:0 0 12px">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#FFFFFF;border-radius:16px">
<tr>
{{with img .ImageURL}}<td width="112" valign="top" style="padding:16px 0 16px 16px"><img src="{{.}}" width="96" height="96" alt="" style="display:block;width:96px;height:96px;border-radius:12px;object-fit:cover;background:#ECEEEF"></td>{{end}}
<td valign="top" style="padding:16px">
  <div style="font-size:16px;font-weight:600;line-height:1.35;color:#14181B">{{.Title}}</div>
  {{if or .Store .Source}}<div style="font-size:13px;color:#5E696F;padding-top:4px">{{.Store}}{{if and .Store .Source}} · {{end}}{{if .Source}}via {{.Source}}{{end}}</div>{{end}}
  <div style="padding-top:10px">
    {{if .PriceCents}}<span style="font-size:22px;font-weight:800;color:#14181B;white-space:nowrap">{{brl .PriceCents}}</span>{{else}}<span style="font-size:16px;color:#5E696F">Sem preço</span>{{end}}
    {{if gt .OldPriceCents .PriceCents}}{{if .PriceCents}}<span style="font-size:14px;color:#5E696F;text-decoration:line-through;padding-left:6px;white-space:nowrap">{{brl .OldPriceCents}}</span>{{end}}{{end}}
    {{with discount .PriceCents .OldPriceCents}}<span style="display:inline-block;margin-left:6px;padding:2px 8px;border-radius:999px;background:#E3F1EA;color:#187A4C;font-size:13px;font-weight:700;white-space:nowrap">-{{.}}%</span>{{end}}
  </div>
  {{if .Coupon}}<div style="padding-top:10px"><span style="display:inline-block;padding:6px 10px;border:1px dashed #0E6577;border-radius:8px;color:#0E6577;font-size:14px">Cupom <strong style="font-family:Menlo,Consolas,monospace">{{.Coupon}}</strong></span></div>{{end}}
  {{with safe .URL}}<table role="presentation" cellpadding="0" cellspacing="0" style="margin-top:14px"><tr><td style="border-radius:10px;background:#0E6577"><a href="{{.}}" style="display:inline-block;padding:10px 20px;color:#FFFFFF;font-size:15px;font-weight:600;text-decoration:none;border-radius:10px">Ver oferta</a></td></tr></table>{{end}}
</td>
</tr>
</table>
</td></tr>
{{end}}{{end}}{{end}}
<tr><td style="padding:16px 4px 0;font-size:12px;line-height:1.5;color:#5E696F">
  Você recebe este resumo porque ele está ligado no ofertas.{{with safe .SettingsURL}} <a href="{{.}}" style="color:#0E6577">Ajustar o resumo diário</a>{{end}}
</td></tr>
</table>
</td></tr></table>
</body></html>
`

// digestText is the plain-text part of the digest.
const digestText = `Ofertas de hoje
{{range .Topics}}{{if .Deals}}
{{.Name}}
{{range .Deals}}
- {{.Title}}
  {{if .PriceCents}}{{brl .PriceCents}}{{else}}Sem preço{{end}}{{if .OldPriceCents}} (antes {{brl .OldPriceCents}}){{end}}{{with discount .PriceCents .OldPriceCents}} -{{.}}%{{end}}{{if .Store}} · {{.Store}}{{end}}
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
