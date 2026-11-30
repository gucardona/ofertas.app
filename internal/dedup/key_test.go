package dedup

import "testing"

// TestProductKey checks the product key and store name taken from final URLs.
func TestProductKey(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		url       string
		wantKey   string
		wantStore string
	}{
		{"amazon dp", "https://www.amazon.com.br/Echo-Dot/dp/B09B8V1LZ3/ref=sr_1_1?tag=x", "amazon:B09B8V1LZ3", "Amazon"},
		{"amazon gp product", "https://amazon.com.br/gp/product/B07XJ8C8F5?th=1", "amazon:B07XJ8C8F5", "Amazon"},
		{"amazon lowercase asin", "https://www.amazon.com.br/x/dp/b09b8v1lz3", "amazon:B09B8V1LZ3", "Amazon"},
		{"amazon without asin", "https://www.amazon.com.br/gp/goldbox", "url:amazon.com.br/gp/goldbox", "amazon.com.br"},
		{"meli dash in path", "https://produto.mercadolivre.com.br/MLB-3456789012-fone-bluetooth-_JM", "meli:MLB3456789012", "Mercado Livre"},
		{"meli no dash", "https://www.mercadolivre.com.br/p/MLB12345678", "meli:MLB12345678", "Mercado Livre"},
		{"meli wid query", "https://www.mercadolivre.com.br/social/x?wid=MLB999888777&foo=1", "meli:MLB999888777", "Mercado Livre"},
		{"meli item_id query", "https://click1.mercadolivre.com.br/c?item_id=MLB555", "meli:MLB555", "Mercado Livre"},
		{"mercadolibre", "https://articulo.mercadolibre.com.ar/MLB-777-x", "meli:MLB777", "Mercado Livre"},
		{"magalu", "https://www.magazineluiza.com.br/smart-tv-55/p/237439800/eletro/", "magalu:237439800", "Magalu"},
		{"magalu alnum code", "https://www.magazineluiza.com.br/notebook/p/abc123def4/in/note/", "magalu:abc123def4", "Magalu"},
		{"magalu com", "https://www.magalu.com/produto/p/xyz789/", "magalu:xyz789", "Magalu"},
		{"kabum", "https://www.kabum.com.br/produto/123456/placa-de-video?x=1", "kabum:123456", "KaBuM!"},
		{"shopee", "https://shopee.com.br/Fone-Bluetooth-i.123456.7891011?sp=1", "shopee:123456.7891011", "Shopee"},
		{"other store", "https://www.example.com/oferta/tv/?utm=1", "url:example.com/oferta/tv", "example.com"},
		{"other store no path", "https://Example.com", "url:example.com", "example.com"},
		{"lookalike host", "https://notamazon.com.br/dp/B09B8V1LZ3", "url:notamazon.com.br/dp/B09B8V1LZ3", "notamazon.com.br"},
		{"unparseable", "://nope", "url:://nope", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			key, store := ProductKey(tt.url)
			if key != tt.wantKey || store != tt.wantStore {
				t.Errorf("ProductKey(%q) = %q, %q; want %q, %q", tt.url, key, store, tt.wantKey, tt.wantStore)
			}
		})
	}
}

// TestTitleKey checks the title-based fallback key.
func TestTitleKey(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		title string
		price int64
		want  string
	}{
		{"accents and case", "Geladeira Frost-Free Électrolux!", 199900, "title:geladeira frost free electrolux|199900"},
		{"portuguese letters", "Pão de Açúcar ÃÕ ñ", 100, "title:pao de acucar ao n|100"},
		{"collapsed spaces", "  TV   LG   55\" ", 250000, "title:tv lg 55|250000"},
		{"unknown price", "Fone", 0, "title:fone|0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := TitleKey(tt.title, tt.price); got != tt.want {
				t.Errorf("TitleKey(%q, %d) = %q; want %q", tt.title, tt.price, got, tt.want)
			}
		})
	}
}
