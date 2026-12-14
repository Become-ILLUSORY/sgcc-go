package main

import (
	"crypto/rand"
	"encoding/hex"

	"github.com/tjfoc/gmsm/sm3"
)

const rsiAlphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

// randomKey returns an n-char alphanumeric string (session keys, ids).
func randomKey(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	out := make([]byte, n)
	for i, v := range b {
		out[i] = rsiAlphabet[int(v)%len(rsiAlphabet)]
	}
	return string(out)
}

// sm4Key: envelope SM4 key is the first 16 bytes of the session key.
func sm4Key(rsi string) []byte {
	b := []byte(rsi)
	if len(b) >= 16 {
		return b[:16]
	}
	out := make([]byte, 16)
	copy(out, b)
	return out
}

func signData(s string) string {
	h := sm3.Sm3Sum([]byte(s))
	return hex.EncodeToString(h)
}
