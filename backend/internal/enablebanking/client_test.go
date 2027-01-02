package enablebanking

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"strings"
	"testing"
	"time"
)

func TestTokenIsSignedRS256(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	c, err := New("app-123", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	if err != nil || c == nil {
		t.Fatalf("New: %v", err)
	}
	tok, err := c.token()
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("want 3 parts, got %d", len(parts))
	}
	var header map[string]string
	var claims map[string]any
	hb, _ := base64.RawURLEncoding.DecodeString(parts[0])
	cb, _ := base64.RawURLEncoding.DecodeString(parts[1])
	_ = json.Unmarshal(hb, &header)
	_ = json.Unmarshal(cb, &claims)
	if header["alg"] != "RS256" || header["typ"] != "JWT" || header["kid"] != "app-123" {
		t.Fatalf("header = %v", header)
	}
	if claims["iss"] != "enablebanking.com" || claims["aud"] != "api.enablebanking.com" {
		t.Fatalf("claims = %v", claims)
	}
	if exp, iat := claims["exp"].(float64), claims["iat"].(float64); exp-iat > 86400 || exp <= float64(time.Now().Unix()) {
		t.Fatalf("bad lifetime: iat=%v exp=%v", iat, exp)
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, sum[:], sig); err != nil {
		t.Fatalf("signature does not verify: %v", err)
	}
	if again, _ := c.token(); again != tok {
		t.Fatal("token should be reused until close to expiry")
	}
}

func TestNewNotConfigured(t *testing.T) {
	if c, err := New("", nil); c != nil || err != nil {
		t.Fatalf("missing config should give nil, nil; got %v %v", c, err)
	}
	if _, err := New("app", []byte("not a key")); err == nil {
		t.Fatal("a bad key should be an error")
	}
}
