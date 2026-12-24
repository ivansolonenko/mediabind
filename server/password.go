package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Passwords are stored as argon2id hashes, in the usual string form:
//
//	$argon2id$v=19$m=19456,t=2,p=1$<salt>$<hash>   (salt and hash in unpadded base64)
//
// The parameters are in the string, so each hash is checked with its own.

// argonParams are the cost settings of an argon2id hash; memory is in KiB.
type argonParams struct {
	memory, time uint32
	threads      uint8
}

// defaultArgon is OWASP's minimum recommendation for argon2id (19 MiB, 2 passes).
var defaultArgon = argonParams{memory: 19 * 1024, time: 2, threads: 1}

const (
	// The maxima only guard against a tampered row that would exhaust memory or hang a sign-in.
	maxArgonMemory  = 256 * 1024
	maxArgonTime    = 10
	maxArgonThreads = 16
	saltLen         = 16
	keyLen          = 32
	argonPrefix     = "argon2id"
)

// passwordParams is a variable so that tests can lower it.
var passwordParams = defaultArgon

// hashSem allows two password hashes at a time: each one takes a core and its
// memory, and a flood of sign-in attempts must not take the whole machine.
var hashSem = make(chan struct{}, 2)

// verifyCount counts password verifications; tests use it to check that a wrong
// username costs the same work as a wrong password.
var verifyCount atomic.Int64

var b64 = base64.RawStdEncoding

var errBadHash = errors.New("malformed password hash")

func argonKey(password string, salt []byte, p argonParams, length int) []byte {
	return argon2.IDKey([]byte(password), salt, p.time, p.memory, p.threads, uint32(length))
}

func decodeSaltKey(s, k string) (salt, key []byte, err error) {
	if salt, err = b64.DecodeString(s); err != nil || len(salt) < 8 {
		return nil, nil, errBadHash
	}
	if key, err = b64.DecodeString(k); err != nil || len(key) < 16 || len(key) > 64 {
		return nil, nil, errBadHash
	}
	return salt, key, nil
}

func parseArgon(encoded string) (p argonParams, salt, key []byte, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != argonPrefix || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return p, nil, nil, errBadHash
	}
	fields := strings.Split(parts[3], ",")
	if len(fields) != 3 {
		return p, nil, nil, errBadHash
	}
	var v [3]uint64
	for i, name := range []string{"m=", "t=", "p="} {
		digits, ok := strings.CutPrefix(fields[i], name)
		if !ok {
			return p, nil, nil, errBadHash
		}
		if v[i], err = strconv.ParseUint(digits, 10, 32); err != nil {
			return p, nil, nil, errBadHash
		}
	}
	// argon2.IDKey panics on zero passes or threads.
	if v[1] < 1 || v[1] > maxArgonTime || v[2] < 1 || v[2] > maxArgonThreads || v[0] < 8*v[2] || v[0] > maxArgonMemory {
		return p, nil, nil, errBadHash
	}
	p = argonParams{memory: uint32(v[0]), time: uint32(v[1]), threads: uint8(v[2])}
	salt, key, err = decodeSaltKey(parts[4], parts[5])
	return p, salt, key, err
}

// hashPassword returns the stored form of a new password.
func hashPassword(password string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hashSem <- struct{}{}
	defer func() { <-hashSem }()
	p := passwordParams
	key := argonKey(password, salt, p, keyLen)
	return fmt.Sprintf("$%s$v=%d$m=%d,t=%d,p=%d$%s$%s", argonPrefix, argon2.Version,
		p.memory, p.time, p.threads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// verifyPassword checks a password against a stored hash in constant time.
func verifyPassword(password, encoded string) bool {
	verifyCount.Add(1)
	hashSem <- struct{}{}
	defer func() { <-hashSem }()
	p, salt, key, err := parseArgon(encoded)
	return err == nil && subtle.ConstantTimeCompare(argonKey(password, salt, p, len(key)), key) == 1
}

// ---------------------------------------------------------------- rules ---

const (
	minPasswordLen = 8
	maxPasswordLen = 128
	minUsernameLen = 3
	maxUsernameLen = 64
)

func validateUsername(username string) (string, error) {
	name := strings.TrimSpace(username)
	n := utf8.RuneCountInString(name)
	if n < minUsernameLen || n > maxUsernameLen {
		return "", fmt.Errorf("The username must be %d to %d characters.", minUsernameLen, maxUsernameLen)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", errors.New("The username must not contain control characters.")
		}
	}
	return name, nil
}

func validatePassword(password, username string) error {
	n := utf8.RuneCountInString(password)
	switch {
	case n < minPasswordLen:
		return fmt.Errorf("The password must be at least %d characters.", minPasswordLen)
	case n > maxPasswordLen:
		return fmt.Errorf("The password must be at most %d characters.", maxPasswordLen)
	case username != "" && strings.EqualFold(password, strings.TrimSpace(username)):
		return errors.New("The password must differ from the username.")
	}
	return nil
}

// validateCredentials checks a new username and password together and returns
// the cleaned username, or every problem found.
func validateCredentials(username, password string) (string, []string) {
	var problems []string
	name, err := validateUsername(username)
	if err != nil {
		problems = append(problems, err.Error())
	}
	if err := validatePassword(password, name); err != nil {
		problems = append(problems, err.Error())
	}
	return name, problems
}
