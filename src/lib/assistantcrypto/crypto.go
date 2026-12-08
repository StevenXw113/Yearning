package assistantcrypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"

	"Yearning-go/src/lib/enc"
	"Yearning-go/src/model"
)

func aead(purpose string) (cipher.AEAD, error) {
	if len(model.C.General.SecretKey) < 16 || purpose == "" {
		return nil, errors.New("assistant encryption is not configured")
	}
	block, err := aes.NewCipher(enc.DeriveKey(model.C.General.SecretKey, "yearning-assistant-aead-v1:"+purpose, 32))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func Seal(purpose string, plaintext []byte) ([]byte, error) {
	g, err := aead(purpose)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return g.Seal(nonce, nonce, plaintext, []byte(purpose)), nil
}

func Open(purpose string, ciphertext []byte) ([]byte, error) {
	g, err := aead(purpose)
	if err != nil {
		return nil, err
	}
	if len(ciphertext) < g.NonceSize()+g.Overhead() {
		return nil, errors.New("invalid encrypted assistant payload")
	}
	return g.Open(nil, ciphertext[:g.NonceSize()], ciphertext[g.NonceSize():], []byte(purpose))
}

func MAC(purpose string, data []byte) string {
	h := hmac.New(sha256.New, enc.DeriveKey(model.C.General.SecretKey, "yearning-assistant-hmac-v1:"+purpose, 32))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}
