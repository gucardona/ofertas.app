package dedup

import (
	"context"
	"database/sql"
	"testing"
	"time"
)

// _t0 is the frozen clock of the store tests.
var _t0 = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

// addOnce runs Add in its own transaction and commits it.
func addOnce(t *testing.T, s *Store, d *sql.DB, p Post, key string) (int64, bool) {
	t.Helper()
	tx, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	id, created, err := s.Add(context.Background(), tx, p, key, "Amazon")
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return id, created
}

// count runs a query that returns one integer.
func count(t *testing.T, d *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := d.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

// TestStoreAdd checks the 72 hour window, the lowest price rule and duplicate posts.
func TestStoreAdd(t *testing.T) {
	t.Parallel()
	post := func(source int64, id string, price int64) Post {
		return Post{SourceID: source, PostID: id, Title: "TV 55", URL: "https://x/" + id, Price: price, PostedAt: _t0}
	}
	tests := []struct {
		name      string
		advance   time.Duration // time between the first and the second Add
		first     Post
		second    Post
		key2      string
		wantSame  bool
		wantPosts int
		wantPrice int // price of the first deal afterwards, 0 for NULL
	}{
		{"second source within window joins", 71 * time.Hour, post(1, "a", 300000), post(2, "b", 300000), "k", true, 2, 300000},
		{"exactly 72 hours still joins", 72 * time.Hour, post(1, "a", 300000), post(2, "b", 300000), "k", true, 2, 300000},
		{"one second past 72 hours is a new deal", 72*time.Hour + time.Second, post(1, "a", 300000), post(2, "b", 300000), "k", false, 1, 300000},
		{"after the window it is a new deal", 73 * time.Hour, post(1, "a", 300000), post(2, "b", 300000), "k", false, 1, 300000},
		{"other key is a new deal", time.Hour, post(1, "a", 300000), post(2, "b", 300000), "other", false, 1, 300000},
		{"lower price wins", time.Hour, post(1, "a", 300000), post(2, "b", 250000), "k", true, 2, 250000},
		{"higher price is ignored", time.Hour, post(1, "a", 300000), post(2, "b", 350000), "k", true, 2, 300000},
		{"unknown price is ignored", time.Hour, post(1, "a", 300000), post(2, "b", 0), "k", true, 2, 300000},
		{"known price fills an unknown one", time.Hour, post(1, "a", 0), post(2, "b", 280000), "k", true, 2, 280000},
		{"same post twice is harmless", time.Hour, post(1, "a", 300000), post(1, "a", 100000), "k", true, 1, 300000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d := openDB(t)
			now := _t0
			s := &Store{Now: func() time.Time { return now }}

			id1, created := addOnce(t, s, d, tt.first, "k")
			if !created {
				t.Fatal("first Add did not create a deal")
			}
			now = now.Add(tt.advance)
			id2, created2 := addOnce(t, s, d, tt.second, tt.key2)

			if same := id1 == id2; same != tt.wantSame {
				t.Errorf("same deal = %v; want %v", same, tt.wantSame)
			}
			if created2 == tt.wantSame {
				t.Errorf("created = %v; want %v", created2, !tt.wantSame)
			}
			if got := count(t, d, `SELECT COUNT(*) FROM deal_posts WHERE deal_id = ?`, id1); got != tt.wantPosts {
				t.Errorf("posts of the first deal = %d; want %d", got, tt.wantPosts)
			}
			if got := count(t, d, `SELECT COALESCE(price_cents, 0) FROM deals WHERE id = ?`, id1); got != tt.wantPrice {
				t.Errorf("price = %d; want %d", got, tt.wantPrice)
			}
		})
	}
}

// TestStoreAddStoresTheFirstPost checks the columns written for a new deal and its post.
func TestStoreAddStoresTheFirstPost(t *testing.T) {
	t.Parallel()
	d := openDB(t)
	s := &Store{Now: func() time.Time { return _t0 }}
	p := Post{SourceID: 3, PostID: "9", Title: "Fone", URL: "https://x/9", Coupon: "OFERTABF20",
		Price: 9900, OldPrice: 19900, PostedAt: _t0.Add(-time.Minute)}
	id, _ := addOnce(t, s, d, p, "amazon:B0")

	var (
		store, title, url, coupon, seen string
		price, old                      int
	)
	err := d.QueryRow(`SELECT store, title, url, coupon, price_cents, old_price_cents, first_seen_at FROM deals WHERE id = ?`, id).
		Scan(&store, &title, &url, &coupon, &price, &old, &seen)
	if err != nil {
		t.Fatal(err)
	}
	if store != "Amazon" || title != "Fone" || url != "https://x/9" || coupon != "OFERTABF20" || price != 9900 ||
		old != 19900 || seen != "2026-11-30T12:00:00Z" {
		t.Errorf("deal = %q %q %q %q %d %d %q", store, title, url, coupon, price, old, seen)
	}
	var posted string
	if err := d.QueryRow(`SELECT posted_at FROM deal_posts WHERE deal_id = ?`, id).Scan(&posted); err != nil {
		t.Fatal(err)
	}
	if posted != "2026-11-30T11:59:00Z" {
		t.Errorf("posted_at = %q", posted)
	}
}

// TestStoreAddZeroValuesAreNull checks that unknown values are stored as NULL.
func TestStoreAddZeroValuesAreNull(t *testing.T) {
	t.Parallel()
	d := openDB(t)
	s := &Store{Now: func() time.Time { return _t0 }}
	id, _ := addOnce(t, s, d, Post{SourceID: 1, PostID: "1", Title: "x", URL: "https://x"}, "k")
	if n := count(t, d, `SELECT COUNT(*) FROM deals WHERE id = ? AND price_cents IS NULL AND old_price_cents IS NULL AND coupon IS NULL`, id); n != 1 {
		t.Error("unknown price, old price and coupon should be NULL")
	}
	if n := count(t, d, `SELECT COUNT(*) FROM deal_posts WHERE deal_id = ? AND price_cents IS NULL AND posted_at = ?`, id, "2026-11-30T12:00:00Z"); n != 1 {
		t.Error("post with unknown price and zero time should have NULL price and posted_at = now")
	}
}

// TestStoreAddKeepsTheFirstImage checks that a deal takes the first photo a post brings and keeps it.
func TestStoreAddKeepsTheFirstImage(t *testing.T) {
	t.Parallel()
	d := openDB(t)
	s := &Store{Now: func() time.Time { return _t0 }}
	img := func(id int64) string {
		var v sql.NullString
		if err := d.QueryRow(`SELECT image_url FROM deals WHERE id = ?`, id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v.String
	}
	id, _ := addOnce(t, s, d, Post{SourceID: 1, PostID: "1", Title: "Fone", URL: "https://x/1"}, "amazon:B1")
	if got := img(id); got != "" {
		t.Fatalf("image of a post without one = %q", got)
	}
	addOnce(t, s, d, Post{SourceID: 2, PostID: "2", Title: "Fone", URL: "https://x/1", Image: "https://cdn1.telesco.pe/file/a.jpg"}, "amazon:B1")
	addOnce(t, s, d, Post{SourceID: 3, PostID: "3", Title: "Fone", URL: "https://x/1", Image: "https://cdn1.telesco.pe/file/b.jpg"}, "amazon:B1")
	if got := img(id); got != "https://cdn1.telesco.pe/file/a.jpg" {
		t.Errorf("image = %q, want the first one a post brought", got)
	}
}
