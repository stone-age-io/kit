package codes

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
)

// letters and digits are A-Z and 0-9 without 0 O 1 I 2 Z, which people misread:
// 23 letters and 7 digits, 30 symbols in all.
const (
	letters = "ABCDEFGHJKLMNPQRSTUVWXY"
	digits  = "3456789"
	symbols = letters + digits
)

// attempts bounds the retry in New. A second attempt is already rare; the bound
// makes a bug fail loudly instead of looping.
const attempts = 8

// New generates a code: `PFX-XXX-XXX`, or `XXX-XXX` when prefix is empty
// (ADR 0003 in platform-docs). A person's code has no prefix (ADR 0013).
//
// taken reports whether the application already holds a code, ignoring case. New
// tries again when it does. taken is a check and not a lock, so the application
// also needs a unique index.
//
// A code is random because a sparse space is a free check digit: a typo almost
// always matches nothing, where a sequential code's typo lands on a neighbour.
//
// This is the only generator. Do not write a copy in another language: a code
// never changes and gets printed, so a difference between two would be
// permanent. A client that wants a code leaves it blank, and the server
// generates it.
func New(prefix string, taken func(code string) (bool, error)) (string, error) {
	for range attempts {
		code, err := random(prefix)
		if err != nil {
			return "", err
		}
		used, err := taken(code)
		if err != nil {
			return "", err
		}
		if !used {
			return code, nil
		}
	}
	return "", fmt.Errorf("no free code under prefix %q after %d attempts", prefix, attempts)
}

func random(prefix string) (string, error) {
	first, err := chunk()
	if err != nil {
		return "", err
	}
	second, err := chunk()
	if err != nil {
		return "", err
	}
	code := first + "-" + second
	if prefix != "" {
		code = prefix + "-" + code
	}
	return code, nil
}

// chunk draws three symbols until they hold at least one letter and one digit,
// so a chunk never spells a word. About half of all draws qualify.
func chunk() (string, error) {
	n := big.NewInt(int64(len(symbols)))
	for {
		var b [3]byte
		for i := range b {
			v, err := rand.Int(rand.Reader, n)
			if err != nil {
				return "", err
			}
			b[i] = symbols[v.Int64()]
		}
		s := string(b[:])
		if strings.ContainsAny(s, letters) && strings.ContainsAny(s, digits) {
			return s, nil
		}
	}
}
