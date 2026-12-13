package server

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"

	"tossr/internal/encryption"
)

// seal encrypts a small secret kept in the database (two-factor secrets, SSO
// client secrets) with a key derived from the master key for that purpose.
// ad binds it to its row, so a sealed value can't be moved to another one.
func (a *App) seal(purpose string, secret []byte, ad string) (string, error) {
	aead, err := a.sealAEAD(purpose)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(aead.Seal(nonce, nonce, secret, []byte(ad))), nil
}

func (a *App) unseal(purpose, sealed, ad string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return nil, err
	}
	aead, err := a.sealAEAD(purpose)
	if err != nil {
		return nil, err
	}
	if len(b) < aead.NonceSize() {
		return nil, encryption.ErrCorrupt
	}
	return aead.Open(nil, b[:aead.NonceSize()], b[aead.NonceSize():], []byte(ad))
}

func (a *App) sealAEAD(purpose string) (cipher.AEAD, error) {
	m := hmac.New(sha256.New, a.masterKey)
	m.Write([]byte(purpose))
	block, err := aes.NewCipher(m.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
