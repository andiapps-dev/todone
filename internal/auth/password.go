package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Passwords are stored as argon2id in the usual encoded form, so the cost can be raised later without a migration:
// each hash says what it was made with. The numbers are OWASP's minimum for argon2id (19 MiB, 2 passes).
const (
	argonMemory  = 19 * 1024
	argonTime    = 2
	argonThreads = 1
	argonKeyLen  = 32
	argonSaltLen = 16
)

// Password length limits, in characters (not bytes: a password of ten Chinese characters or ten emoji is as long as ten
// letters, and a sentence in Greek must not be refused for using two bytes a letter). The ceiling stops someone sending
// a megabyte to be hashed; the floor is what NIST asks of a password that has nothing else guarding it. There are
// deliberately no "must contain a symbol" rules.
const (
	MinPassword = 10
	MaxPassword = 200
)

// hashSlots bounds how many passwords are being hashed at once. Each takes 19 MiB, and sign-in needs no session, so
// without a bound a burst of requests could use all of the server's memory. Others wait their turn.
var hashSlots = make(chan struct{}, 4)

func hashSlot() func() {
	hashSlots <- struct{}{}
	return func() { <-hashSlots }
}

// ErrPassword is a password ToDone will not accept; its text is for the person who typed it.
type ErrPassword string

func (e ErrPassword) Error() string { return string(e) }

// fitsToTry is whether a password typed at sign-in is short enough to be worth hashing. A character is at most four
// bytes, so the byte test is cheap and keeps a huge body from being counted at all.
func fitsToTry(password string) bool {
	return len(password) <= 4*MaxPassword && utf8.RuneCountInString(password) <= MaxPassword
}

// CheckPassword says why a new password is not acceptable, or nil.
func CheckPassword(password, username string) error {
	switch n := utf8.RuneCountInString(password); {
	case n < MinPassword:
		return ErrPassword(fmt.Sprintf("Use at least %d characters.", MinPassword))
	case !fitsToTry(password):
		return ErrPassword(fmt.Sprintf("Use at most %d characters.", MaxPassword))
	case strings.EqualFold(strings.TrimSpace(password), username):
		return ErrPassword("The password can't be your username.")
	}
	return nil
}

// HashPassword returns the encoded argon2id hash of a password.
func HashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	release := hashSlot()
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	release()
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword reports whether password matches an encoded hash, comparing in constant time. A hash it cannot read
// never matches.
func VerifyPassword(password, encoded string) bool {
	var version int
	var m uint32
	var t uint32
	var p uint8
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	// Refuse costs far beyond what this server writes: a poisoned row must not be a way to exhaust memory.
	if m == 0 || m > 1024*1024 || t == 0 || t > 20 || p == 0 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false
	}
	release := hashSlot()
	got := argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(want)))
	release()
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash is checked when there is no such account, so "no such person" takes as long as "wrong password".
var dummyHash, _ = HashPassword("not-a-real-password")
