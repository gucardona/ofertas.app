package source_test

import (
	"testing"

	"ofertas/internal/source"
)

func TestParsePrices(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		give    string
		wantNow int64
		wantWas int64
	}{
		{name: "de por", give: "De R$299,90 Por R$ 127,53", wantNow: 12753, wantWas: 29990},
		{name: "por with colon and thousands", give: "Por: R$1.149,00 no Pix", wantNow: 114900},
		{name: "bare amount", give: "R$ 3.689", wantNow: 368900},
		{name: "upper case por without decimals", give: "POR: R$ 469 em até 9x sem juros", wantNow: 46900},
		{name: "de and por on lines", give: "De: R$ 1.999,99\nPor: R$ 1.416,79", wantNow: 141679, wantWas: 199999},
		{name: "old then bare current", give: "39% OFF\nDe R$ 461,90\nR$ 283,50", wantNow: 28350, wantWas: 46190},
		{name: "pix then installment total", give: "Por R$ 4.986,06 (no Pix) ou R$ 5.541,18 (18x)", wantNow: 498606},
		{name: "installments are not prices", give: "Por R$ 349,10 (no Pix)\nOu 7x de R$ 57 no cartão", wantNow: 34910},
		{name: "gift voucher is not a price", give: "Por R$ 5.693,22\nganha um vale-presente de R$200", wantNow: 569322},
		{name: "old not above current is dropped", give: "De R$ 100,00 Por R$ 120,00", wantNow: 12000},
		{name: "single decimal digit", give: "Por R$ 9,5", wantNow: 950},
		{name: "non-breaking space", give: "Por R$\u00a0199,00", wantNow: 19900},
		{name: "discount and minimum are not prices", give: "Cupom Shopee: R$ 10 OFF acima de R$ 99", wantNow: 0},
		{name: "no price", give: "Cupom de desconto no app", wantNow: 0},
		{name: "empty", give: "", wantNow: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gotNow, gotWas := source.ParsePrices(tt.give)
			if gotNow != tt.wantNow || gotWas != tt.wantWas {
				t.Errorf("ParsePrices(%q) = (%d, %d), want (%d, %d)", tt.give, gotNow, gotWas, tt.wantNow, tt.wantWas)
			}
		})
	}
}

func TestParseCoupon(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		give string
		want string
	}{
		{name: "use o cupom with colon", give: "Use o Cupom: BF2026", want: "BF2026"},
		{name: "emoji and lower case", give: "🔥 Use o cupom SAMSUNG200 (resgate)", want: "SAMSUNG200"},
		{name: "cupom colon", give: "🎟 CUPOM: GUS12\n", want: "GUS12"},
		{name: "prose word is skipped", give: "cupom de desconto\nCupom: ABC10", want: "ABC10"},
		{name: "code on the next line is not taken", give: "use o cupom\nCompre aqui", want: ""},
		{name: "word after cupom is not a code", give: "Cupom Shopee: R$ 10 OFF", want: ""},
		{name: "no coupon", give: "Por R$ 10", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := source.ParseCoupon(tt.give); got != tt.want {
				t.Errorf("ParseCoupon(%q) = %q, want %q", tt.give, got, tt.want)
			}
		})
	}
}

func TestParseTitle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		give string
		want string
	}{
		{name: "leading emoji", give: "🔥 Antena Starlink Mini X\nmais", want: "Antena Starlink Mini X"},
		{name: "blank lines and invisible space", give: "\n\u200b\n⚫️ Micro-ondas 33L\nPOR: R$ 469", want: "Micro-ondas 33L"},
		{name: "price after bar", give: "Smart Tv 55\" LG | De R$8.499,00 Por R$ 5.693,22", want: "Smart Tv 55\" LG"},
		{name: "price after name", give: "Fone JBL De R$ 999,00 Por R$ 620,10", want: "Fone JBL"},
		{name: "keeps a leading parenthesis", give: "(Lançamento 2026) Smart Tv TCL", want: "(Lançamento 2026) Smart Tv TCL"},
		{name: "empty", give: "  \n", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := source.ParseTitle(tt.give); got != tt.want {
				t.Errorf("ParseTitle(%q) = %q, want %q", tt.give, got, tt.want)
			}
		})
	}
}

func TestValidHandle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		give string
		want bool
	}{
		{give: "vrlofertas", want: true},
		{give: "a_b12", want: true},
		{give: "abcd", want: false},
		{give: "", want: false},
		{give: "has-dash", want: false},
		{give: "../etc/passwd", want: false},
		{give: "with space", want: false},
		{give: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.give, func(t *testing.T) {
			t.Parallel()

			if got := source.ValidHandle(tt.give); got != tt.want {
				t.Errorf("ValidHandle(%q) = %v, want %v", tt.give, got, tt.want)
			}
		})
	}
}
