package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// Config holds everything that must survive restarts. It is stored
// AES-256-GCM encrypted with a PBKDF2-HMAC-SHA256 key derived from a
// machine-local secret file (0600) unless SGCC_PASSPHRASE is set.
type Config struct {
	SetupDone      bool    `json:"setup_done"`
	AccessPassHash string  `json:"access_pass_hash"` // salt:hash hex, PBKDF2
	QQEmail        string  `json:"qq_email"`
	QQAuthCode     string  `json:"qq_auth_code"`
	MailTo         string  `json:"mail_to"`
	LowBalanceYuan float64 `json:"low_balance_yuan"`

	// SGCC session (hosted token; never logged)
	Phone        string `json:"phone,omitempty"`
	AOPToken     string `json:"aop_token,omitempty"`
	AccessToken  string `json:"access_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	AccessExpiry int64  `json:"access_expiry,omitempty"` // unix seconds
	UserID       string `json:"user_id,omitempty"`
	OpenID       string `json:"open_id,omitempty"`
	AssocID      string `json:"assoc_id,omitempty"` // AOP_RSI32
	DeviceToken  string `json:"device_token,omitempty"`
}

type configStore struct {
	mu   sync.Mutex
	path string
	key  []byte
	cfg  Config
}

func pbkdf2SHA256(password, salt []byte, iter, keyLen int) []byte {
	hLen := 32
	numBlocks := (keyLen + hLen - 1) / hLen
	var dk []byte
	for block := 1; block <= numBlocks; block++ {
		mac := hmac.New(sha256.New, password)
		mac.Write(salt)
		var blk [4]byte
		binary.BigEndian.PutUint32(blk[:], uint32(block))
		mac.Write(blk[:])
		u := mac.Sum(nil)
		t := make([]byte, len(u))
		copy(t, u)
		for i := 1; i < iter; i++ {
			mac = hmac.New(sha256.New, password)
			mac.Write(u)
			u = mac.Sum(nil)
			for j := range t {
				t[j] ^= u[j]
			}
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}

func machineSecret(dir string) ([]byte, error) {
	if v := os.Getenv("SGCC_PASSPHRASE"); v != "" {
		return []byte(v), nil
	}
	p := filepath.Join(dir, ".machine-secret")
	if b, err := os.ReadFile(p); err == nil {
		if len(b) >= 32 {
			return b, nil
		}
		return nil, errors.New("本地密钥文件损坏，请恢复备份或删除 data 目录重新设置")
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	b := make([]byte, 48)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return nil, err
	}
	return b, nil
}

func openConfig(dir string) (*configStore, error) {
	secret, err := machineSecret(dir)
	if err != nil {
		return nil, err
	}
	s := &configStore{path: filepath.Join(dir, "config.enc")}
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		s.key = pbkdf2SHA256(secret, []byte("sgcc-go-config-v1"), 600_000, 32)
		s.cfg = Config{LowBalanceYuan: 20}
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var blob struct {
		Salt string `json:"salt"`
		CT   string `json:"ct"`
	}
	if err := json.Unmarshal(raw, &blob); err != nil {
		return nil, err
	}
	salt, err := base64.StdEncoding.DecodeString(blob.Salt)
	if err != nil {
		return nil, err
	}
	ct, err := base64.StdEncoding.DecodeString(blob.CT)
	if err != nil {
		return nil, err
	}
	s.key = pbkdf2SHA256(secret, salt, 600_000, 32)
	plain, err := aesGCMDecrypt(s.key, ct)
	if err != nil {
		return nil, errors.New("配置解密失败：若改过 SGCC_PASSPHRASE 请恢复原口令；否则删除 data/config.enc 重新设置（历史数据保留）")
	}
	if err := json.Unmarshal(plain, &s.cfg); err != nil {
		return nil, err
	}
	return s, nil
}

func aesGCMEncrypt(key, plain []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plain, nil), nil
}

func aesGCMDecrypt(key, ct []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(ct) < gcm.NonceSize() {
		return nil, errors.New("ciphertext too short")
	}
	return gcm.Open(nil, ct[:gcm.NonceSize()], ct[gcm.NonceSize():], nil)
}

func (s *configStore) get() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

func (s *configStore) update(fn func(*Config)) error {
	return s.updateIf(func(c *Config) bool { fn(c); return true })
}

// updateIf applies fn under lock; fn returning false aborts without
// persisting (used for setup race and token generation guards).
func (s *configStore) updateIf(fn func(*Config) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.cfg
	if !fn(&s.cfg) {
		s.cfg = old
		return errUpdateAborted
	}
	if err := s.persistLocked(); err != nil {
		s.cfg = old
		return err
	}
	return nil
}

var errUpdateAborted = errors.New("update aborted")

func (s *configStore) persistLocked() error {
	plain, err := json.Marshal(s.cfg)
	if err != nil {
		return err
	}
	ct, err := aesGCMEncrypt(s.key, plain)
	if err != nil {
		return err
	}
	// Fixed salt label: key already derived; store salt placeholder for
	// format stability. (Key derivation salt is constant per install
	// because the machine secret itself is random.)
	blob, _ := json.Marshal(map[string]string{
		"salt": base64.StdEncoding.EncodeToString([]byte("sgcc-go-config-v1")),
		"ct":   base64.StdEncoding.EncodeToString(ct),
	})
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, blob, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// assocID returns the persistent AOP_RSI32, creating it atomically.
func (s *configStore) assocID(gen func() string) string {
	if id := s.get().AssocID; id != "" {
		return id
	}
	id := gen()
	_ = s.updateIf(func(c *Config) bool {
		if c.AssocID != "" {
			id = c.AssocID
			return false
		}
		c.AssocID = id
		return true
	})
	if cur := s.get().AssocID; cur != "" {
		return cur
	}
	return id
}

func hashAccessPassword(pw string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	h := pbkdf2SHA256([]byte(pw), salt, 210_000, 32)
	return base64.StdEncoding.EncodeToString(salt) + ":" + base64.StdEncoding.EncodeToString(h)
}

func checkAccessPassword(pw, stored string) bool {
	var saltB64, hashB64 string
	for i, c := range stored {
		if c == ':' {
			saltB64, hashB64 = stored[:i], stored[i+1:]
			break
		}
	}
	salt, err1 := base64.StdEncoding.DecodeString(saltB64)
	want, err2 := base64.StdEncoding.DecodeString(hashB64)
	if err1 != nil || err2 != nil {
		return false
	}
	got := pbkdf2SHA256([]byte(pw), salt, 210_000, 32)
	return hmac.Equal(got, want)
}
