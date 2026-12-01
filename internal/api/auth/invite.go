package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"math/big"
	"strings"
	"time"

	"ofertas/internal/api/httpx"
)

// inviteAlphabet is Crockford base32 without 0 and 1 (no I, L, O, U either), so a code read aloud or
// copied by hand has no look-alike characters. 12 characters of 30 symbols give about 59 bits.
const inviteAlphabet = "23456789ABCDEFGHJKMNPQRSTVWXYZ"

// newInviteCode returns a random code formatted XXXX-XXXX-XXXX.
func newInviteCode() (string, error) {
	var b strings.Builder
	for i := 0; i < 12; i++ {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(inviteAlphabet))))
		if err != nil {
			return "", err
		}
		b.WriteByte(inviteAlphabet[n.Int64()])
	}
	return b.String(), nil
}

// normalizeInvite makes "k3j9 xq2m-7prt" and "K3J9-XQ2M-7PRT" the same code.
func normalizeInvite(code string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, code))
}

// inviteHash returns the SHA-256 of the normalized code; only the hash is stored.
func inviteHash(code string) []byte {
	h := sha256.Sum256([]byte(normalizeInvite(code)))
	return h[:]
}

// inviteAttempts is how many codes CreateInvite draws before giving up on collisions.
const inviteAttempts = 3

// errInviteCollision is returned when every code drawn was already stored.
var errInviteCollision = errors.New("auth: could not draw an unused invite code")

// CreateInvite stores a new single-use invite code valid for ttl from now and returns it; only its hash is kept.
// The hash is the table's primary key, so a code that is already stored is refused by the insert and a new one is
// drawn, up to three times.
func CreateInvite(ctx context.Context, d *sql.DB, now time.Time, ttl time.Duration) (string, time.Time, error) {
	return createInvite(ctx, d, now, ttl, newInviteCode)
}

// createInvite is CreateInvite with the code generator passed in, so a test can force a collision.
func createInvite(ctx context.Context, d *sql.DB, now time.Time, ttl time.Duration, gen func() (string, error)) (string, time.Time, error) {
	exp := now.UTC().Add(ttl)
	for range inviteAttempts {
		code, err := gen()
		if err != nil {
			return "", time.Time{}, err
		}
		_, err = d.ExecContext(ctx, `INSERT INTO invite_codes (code_hash, expires_at) VALUES (?, ?)`,
			inviteHash(code), exp.Format(httpx.TSLayout))
		if err == nil {
			return code, exp, nil
		}
		if !httpx.IsUnique(err) {
			return "", time.Time{}, err
		}
	}
	return "", time.Time{}, errInviteCollision
}
