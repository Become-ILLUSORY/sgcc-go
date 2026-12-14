package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/tjfoc/gmsm/sm2"
	"github.com/tjfoc/gmsm/sm3"
	"github.com/tjfoc/gmsm/sm4"
)

const rsiAlphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

// randomKey mirrors the mini program's randomkey(false, n).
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

func sm2PublicKey() (*sm2.PublicKey, error) {
	raw, err := hex.DecodeString(appSM2PublicKey)
	if err != nil {
		return nil, err
	}
	if len(raw) != 65 || raw[0] != 0x04 {
		return nil, fmt.Errorf("unexpected SM2 public key format")
	}
	return &sm2.PublicKey{
		Curve: sm2.P256Sm2(),
		X:     new(big.Int).SetBytes(raw[1:33]),
		Y:     new(big.Int).SetBytes(raw[33:65]),
	}, nil
}

// encryptSKey: skey = hex("04" || SM2-C1C3C2(RSI)) — gmsm already
// returns the 0x04-prefixed C1C3C2 ciphertext, matching the JS
// `"04" + sm2.doEncrypt(rsi, publicKey, 1)`.
func encryptSKey(rsi string) (string, error) {
	pub, err := sm2PublicKey()
	if err != nil {
		return "", err
	}
	ct, err := sm2.Encrypt(pub, []byte(rsi), rand.Reader, sm2.C1C3C2)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(ct), nil
}

// sm4Key: the JS SM4 implementation uses the first 16 UTF-8 bytes of
// the RSI string as the key (spawnEncryptRoundKeys reads key[0..15]).
func sm4Key(rsi string) []byte {
	b := []byte(rsi)
	if len(b) >= 16 {
		return b[:16]
	}
	out := make([]byte, 16)
	copy(out, b)
	return out
}

func sm4ECBEncrypt(rsi string, plaintext []byte) (string, error) {
	block, err := sm4.NewCipher(sm4Key(rsi))
	if err != nil {
		return "", err
	}
	pad := 16 - len(plaintext)%16
	buf := make([]byte, len(plaintext)+pad)
	copy(buf, plaintext)
	for i := len(plaintext); i < len(buf); i++ {
		buf[i] = byte(pad)
	}
	out := make([]byte, len(buf))
	for i := 0; i < len(buf); i += 16 {
		block.Encrypt(out[i:i+16], buf[i:i+16])
	}
	return base64.StdEncoding.EncodeToString(out), nil
}

func sm4ECBDecrypt(rsi, b64 string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || len(raw)%16 != 0 {
		return nil, fmt.Errorf("ciphertext length %d not multiple of 16", len(raw))
	}
	block, err := sm4.NewCipher(sm4Key(rsi))
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(raw))
	for i := 0; i < len(raw); i += 16 {
		block.Decrypt(out[i:i+16], raw[i:i+16])
	}
	pad := int(out[len(out)-1])
	if pad < 1 || pad > 16 || pad > len(out) {
		return nil, fmt.Errorf("invalid PKCS7 padding")
	}
	for _, v := range out[len(out)-pad:] {
		if int(v) != pad {
			return nil, fmt.Errorf("invalid PKCS7 padding bytes")
		}
	}
	return out[:len(out)-pad], nil
}

func signData(s string) string {
	h := sm3.Sm3Sum([]byte(s))
	return hex.EncodeToString(h)
}

// envelope is the wire format {client_id, skey, data, sign, timestamp}.
type envelope struct {
	ClientID  string `json:"client_id"`
	SKey      string `json:"skey"`
	Data      string `json:"data"`
	Sign      string `json:"sign"`
	Timestamp int64  `json:"timestamp"`
}

func buildEnvelope(rsi string, plaintextJSON []byte) (*envelope, error) {
	skey, err := encryptSKey(rsi)
	if err != nil {
		return nil, err
	}
	data, err := sm4ECBEncrypt(rsi, plaintextJSON)
	if err != nil {
		return nil, err
	}
	ts := time.Now().UnixMilli()
	return &envelope{
		ClientID:  appClientID,
		SKey:      skey,
		Data:      data,
		Sign:      signData(skey + data + strconv.FormatInt(ts, 10)),
		Timestamp: ts,
	}, nil
}
