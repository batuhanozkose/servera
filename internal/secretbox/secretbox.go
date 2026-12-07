// Package secretbox encrypts small secrets (variable values, credentials) at rest
// with AES-256-GCM. Each value gets a random nonce; the key version byte allows
// key rotation later without re-encrypting everything at once.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
)

const version1 byte = 1

// Box encrypts and decrypts values with one 32-byte key.
type Box struct {
	aead cipher.AEAD
}

// New creates a Box from a 32-byte key.
func New(key []byte) (*Box, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("secret key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

// FromBase64 creates a Box from a base64-encoded (std or URL) 32-byte key.
func FromBase64(s string) (*Box, error) {
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if key, err := enc.DecodeString(s); err == nil {
			return New(key)
		}
	}
	return nil, errors.New("secret key is not valid base64")
}

// GenerateKey returns a new random key, base64 encoded.
func GenerateKey() string {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(key)
}

// Seal encrypts plaintext. additional is authenticated but not encrypted; use it to
// bind a ciphertext to its row (e.g. the variable id) so values cannot be swapped.
func (b *Box) Seal(plaintext, additional []byte) []byte {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic(err)
	}
	out := make([]byte, 0, 1+len(nonce)+len(plaintext)+b.aead.Overhead())
	out = append(out, version1)
	out = append(out, nonce...)
	return b.aead.Seal(out, nonce, plaintext, additional)
}

// Open decrypts a value produced by Seal.
func (b *Box) Open(ciphertext, additional []byte) ([]byte, error) {
	ns := b.aead.NonceSize()
	if len(ciphertext) < 1+ns+b.aead.Overhead() || ciphertext[0] != version1 {
		return nil, errors.New("secretbox: malformed ciphertext")
	}
	return b.aead.Open(nil, ciphertext[1:1+ns], ciphertext[1+ns:], additional)
}
