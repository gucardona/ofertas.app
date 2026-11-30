package auth

import "net/http"

// InviteAlphabet exposes inviteAlphabet to the tests.
const InviteAlphabet = inviteAlphabet

// NewInviteCode exposes newInviteCode to the tests.
var NewInviteCode = newInviteCode

// NormalizeInvite exposes normalizeInvite to the tests.
var NormalizeInvite = normalizeInvite

// RegistrationMode exposes registrationMode to the tests.
type RegistrationMode = registrationMode

// The registration modes, exposed to the tests.
const (
	ModeOpen   = modeOpen
	ModeCode   = modeCode
	ModeClosed = modeClosed
)

// ModeFor exposes modeFor to the tests.
var ModeFor = modeFor

// ClientIP exposes clientIP to the tests.
func ClientIP(r *http.Request) string { return clientIP(r) }

// SetInviteGenerator replaces how CreateInvite draws a code and returns the previous one, so a test can force a
// collision.
func SetInviteGenerator(f func() (string, error)) func() (string, error) {
	old := inviteGenerator
	inviteGenerator = f
	return old
}
