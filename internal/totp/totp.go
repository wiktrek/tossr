// Package totp implements time-based one-time codes (RFC 6238: SHA-1,
// 6 digits, 30 s steps), as used by every authenticator app.
package totp

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	Step   = 30 // seconds per code
	Digits = 6
	skew   = 1 // accept the previous and next step for clock drift
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// EncodeSecret is the secret as authenticator apps expect it (base32, no padding).
func EncodeSecret(secret []byte) string { return b32.EncodeToString(secret) }

// URI is the otpauth:// link (shown as a QR code) that adds the account to an app.
func URI(secret []byte, issuer, account string) string {
	return (&url.URL{Scheme: "otpauth", Host: "totp", Path: "/" + issuer + ":" + account,
		RawQuery: url.Values{"secret": {EncodeSecret(secret)}, "issuer": {issuer}, "digits": {"6"}, "period": {"30"}}.Encode()}).String()
}

// Code is the HOTP code for a counter (RFC 4226).
func Code(secret []byte, counter uint64) string {
	m := hmac.New(sha1.New, secret)
	var c [8]byte
	binary.BigEndian.PutUint64(c[:], counter)
	m.Write(c[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", Digits, v%1_000_000)
}

// Match returns the time step the code belongs to, if it is valid at the
// given time and newer than the last step used (so a code can't be replayed).
func Match(secret []byte, code string, last int64, at time.Time) (int64, bool) {
	cur := at.Unix() / Step
	for d := int64(-skew); d <= skew; d++ {
		step := cur + d
		if step > last && subtle.ConstantTimeCompare([]byte(Code(secret, uint64(step))), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// Normalize strips the spaces and dashes people type or paste, and lowercases.
func Normalize(c string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "-", "", "\t", "").Replace(c))
}
