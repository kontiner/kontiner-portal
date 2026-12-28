package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Argon2id parameters: the memory-constrained choice of RFC 9106.
const (
	argonTime    = 3
	argonMemory  = 64 * 1024 // KiB
	argonThreads = 4
	argonKeyLen  = 32
	argonSaltLen = 16
)

const (
	minPassword = 12  // characters
	maxPassword = 256 // bytes
)

// ErrWeakPassword wraps the reason a new password is refused.
var ErrWeakPassword = errors.New("choose another password")

// commonWords are what most common passwords are built from.
var commonWords = []string{
	"password", "passw", "passphrase", "qwertyuiop", "qwerty", "asdfghjkl", "asdf", "zxcvbnm", "zxcv", "qazwsx",
	"admin", "administrator", "root", "user", "login", "welcome", "letmein", "iloveyou", "changeme", "secret",
	"monkey", "dragon", "football", "baseball", "sunshine", "princess", "superman", "batman", "master", "shadow",
	"trustno", "default", "guest", "test", "abc", "kontiner", "portal", "server", "indonesia", "bismillah", "sayang", "rahasia",
}

var leet = strings.NewReplacer("0", "o", "1", "i", "3", "e", "4", "a", "5", "s", "7", "t", "@", "a", "$", "s", "!", "i")

// CheckNewPassword refuses a password that is short, or only made of common
// words, the user's name, digits, and symbols.
func CheckNewPassword(user, password string) error {
	if utf8.RuneCountInString(password) < minPassword {
		return fmt.Errorf("%w: use at least %d characters", ErrWeakPassword, minPassword)
	}
	if len(password) > maxPassword {
		return fmt.Errorf("%w: use at most %d bytes", ErrWeakPassword, maxPassword)
	}
	lower := strings.ToLower(password)
	different := map[rune]bool{}
	for _, r := range lower {
		different[r] = true
	}
	if len(different) < 5 {
		return fmt.Errorf("%w: it repeats too few characters", ErrWeakPassword)
	}
	for _, s := range []string{lower, leet.Replace(lower)} {
		for _, w := range append([]string{strings.ToLower(user)}, commonWords...) {
			s = strings.ReplaceAll(s, w, " ")
		}
		letters := 0
		for _, r := range s {
			if unicode.IsLetter(r) {
				letters++
			}
		}
		if letters < 4 {
			return fmt.Errorf("%w: it is made of common words or digits", ErrWeakPassword)
		}
	}
	return nil
}

// hashing bounds how many hashes are computed at once in the process: each
// takes 64 MiB.
var hashing = make(chan struct{}, 2)

func hashPassword(password string) string {
	hashing <- struct{}{}
	defer func() { <-hashing }()
	salt := make([]byte, argonSaltLen)
	rand.Read(salt) // never fails
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	enc := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads, enc(salt), enc(key))
}

// verifyPassword checks password against a hash with the parameters in it,
// so that they can be raised later. The caller holds a place in hashing.
func verifyPassword(hash, password string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var version int
	var memory, passes uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &passes, &threads); err != nil {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, passes, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}
