package sts_web_identity_alg_none_accepted

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

func TestToken(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := provider{issuer: "http://localhost", key: key}
	verify := func(token string) bool {
		end := strings.LastIndex(token, ".")
		signature, err := base64.RawURLEncoding.DecodeString(token[end+1:])
		digest := sha256.Sum256([]byte(token[:end]))
		return err == nil && rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], signature) == nil
	}
	signed := p.token(t, "RS256", "a")
	if !verify(signed) {
		t.Error("the signature of a token is wrong")
	}
	if verify(replaceSignature(signed, p.token(t, "RS256", "b"))) {
		t.Error("the signature of another token is right")
	}
	if unsigned := p.token(t, "none", "a"); strings.Count(unsigned, ".") != 2 || !strings.HasSuffix(unsigned, ".") {
		t.Errorf("a token without a signature: %s", unsigned)
	}
}
