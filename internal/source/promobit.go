package source

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"
)

const (
	// promobitOfferBase is where a Promobit offer page lives.
	promobitOfferBase = "https://www.promobit.com.br/oferta/"

	// promobitImageBase is where Promobit serves offer photos, at 180 pixels.
	promobitImageBase = "https://i.promobit.com.br/180/"

	// promobitTimeLayout is how Promobit writes offerPublished, with an offset
	// that has no colon.
	promobitTimeLayout = "2006-01-02T15:04:05-0700"

	// promobitCouponPriceType marks offers whose price is a placeholder.
	promobitCouponPriceType = "COUPON"
)

// ErrNoOffers is returned when the Promobit page has no offer list.
var ErrNoOffers = errors.New("source: promobit page has no offers")

// Promobit reads the offers embedded in the Promobit "recentes" page.
type Promobit struct {
	// URL is the page to fetch, normally "https://www.promobit.com.br/ofertas/recentes/".
	URL string
	// Client does the request; it carries the timeout.
	Client *http.Client
	// OfferBase is where offer pages live; "https://www.promobit.com.br/oferta/" when empty. OfferStatus fetches
	// nothing outside it.
	OfferBase string
}

// ErrNotAnOffer is returned by OfferStatus for a URL that is not a Promobit offer page.
var ErrNotAnOffer = errors.New("source: not a promobit offer page")

// OfferStatus returns the status Promobit shows for the offer page at offerURL: "APPROVED" while it runs,
// "FINISHED" once it ended. It refuses any URL outside OfferBase.
func (p *Promobit) OfferStatus(ctx context.Context, offerURL string) (string, error) {
	base := p.OfferBase
	if base == "" {
		base = promobitOfferBase
	}
	if !strings.HasPrefix(offerURL, base) || len(offerURL) == len(base) {
		return "", ErrNotAnOffer
	}
	body, err := get(ctx, p.Client, offerURL)
	if err != nil {
		return "", err
	}
	raw, err := nextData(body)
	if err != nil {
		return "", err
	}
	var data struct {
		Props struct {
			PageProps struct {
				ServerOffer struct {
					Status string `json:"offerStatusName"`
				} `json:"serverOffer"`
			} `json:"pageProps"`
		} `json:"props"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return "", fmt.Errorf("source: decode promobit offer: %w", err)
	}
	if data.Props.PageProps.ServerOffer.Status == "" {
		return "", fmt.Errorf("source: promobit offer page has no status")
	}
	return data.Props.PageProps.ServerOffer.Status, nil
}

// promobitOffer is the part of a Promobit offer this package reads.
type promobitOffer struct {
	ID        int64   `json:"offerId"`
	Slug      string  `json:"offerSlug"`
	Title     string  `json:"offerTitle"`
	Price     float64 `json:"offerPrice"`
	OldPrice  float64 `json:"offerOldPrice"`
	PriceType string  `json:"offerPriceType"`
	Coupon    *string `json:"offerCoupon"`
	Store     string  `json:"storeName"`
	Published string  `json:"offerPublished"`
	Photo     string  `json:"offerPhoto"`
}

// promobitData is the shape of the __NEXT_DATA__ document up to the offers.
type promobitData struct {
	Props struct {
		PageProps struct {
			ServerOffers struct {
				Offers []promobitOffer `json:"offers"`
			} `json:"serverOffers"`
		} `json:"pageProps"`
	} `json:"props"`
}

// Fetch returns the offers whose id is greater than lastPostID, oldest first.
// Ids are compared as integers.
func (p *Promobit) Fetch(ctx context.Context, lastPostID string) ([]Post, error) {
	var last int64
	if lastPostID != "" {
		var err error
		if last, err = strconv.ParseInt(lastPostID, 10, 64); err != nil {
			return nil, fmt.Errorf("source: invalid last post id %q: %w", lastPostID, err)
		}
	}

	body, err := get(ctx, p.Client, p.URL)
	if err != nil {
		return nil, err
	}
	raw, err := nextData(body)
	if err != nil {
		return nil, err
	}
	var data promobitData
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, fmt.Errorf("source: decode promobit data: %w", err)
	}
	offers := data.Props.PageProps.ServerOffers.Offers
	if offers == nil {
		return nil, ErrNoOffers
	}

	var posts []Post
	for _, o := range offers {
		if o.ID <= last || o.Slug == "" {
			continue
		}
		posts = append(posts, o.post())
	}
	slices.SortFunc(posts, func(a, b Post) int {
		return compareIDs(a.PostID, b.PostID)
	})
	return posts, nil
}

// compareIDs orders two numeric ids as integers.
func compareIDs(a, b string) int {
	x, _ := strconv.ParseInt(a, 10, 64)
	y, _ := strconv.ParseInt(b, 10, 64)
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

// post converts an offer into a Post.
func (o promobitOffer) post() Post {
	p := Post{
		PostID: strconv.FormatInt(o.ID, 10),
		Text:   o.Title,
		Title:  o.Title,
		URL:    promobitOfferBase + o.Slug + "/",
		Store:  o.Store,
	}
	if o.Photo != "" && !strings.Contains(o.Photo, "..") {
		p.Image = ImageURL(promobitImageBase + strings.TrimPrefix(o.Photo, "/"))
	}
	if o.Coupon != nil {
		p.Coupon = *o.Coupon
	}
	if o.PriceType != promobitCouponPriceType {
		p.Price = toCents(o.Price)
		p.OldPrice = toCents(o.OldPrice)
		if p.OldPrice <= p.Price {
			p.OldPrice = 0
		}
	}
	if at, err := time.Parse(promobitTimeLayout, o.Published); err == nil {
		p.PostedAt = at.UTC()
	}
	return p
}

// toCents converts reais to cents, rounding to the nearest cent.
func toCents(reais float64) int64 {
	if reais <= 0 {
		return 0
	}
	return int64(math.Round(reais * 100))
}

// nextData returns the JSON inside the <script id="__NEXT_DATA__"> element.
func nextData(body []byte) ([]byte, error) {
	doc, err := xhtml.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("source: parse promobit page: %w", err)
	}
	script := find(doc, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && n.Data == "script" && attr(n, "id") == "__NEXT_DATA__"
	})
	if script == nil || script.FirstChild == nil {
		return nil, ErrNoOffers
	}
	return []byte(script.FirstChild.Data), nil
}
