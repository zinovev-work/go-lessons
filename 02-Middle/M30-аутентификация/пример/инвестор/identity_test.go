package identity

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"github.com/coreos/go-oidc/v3/oidc"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"testing"
	"time"
)

type login struct{ Issuer, Subject string }

func TestLocalIssuer(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: priv}, nil)
	if err != nil {
		t.Fatal(err)
	}
	const issuer = "https://issuer.example.test"
	now := time.Unix(1000, 0)
	verifier := oidc.NewVerifier(issuer, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{pub}}, &oidc.Config{ClientID: "portfolio", Now: func() time.Time { return now }, SupportedSigningAlgs: []string{oidc.EdDSA}})
	for _, tc := range []struct {
		name, iss, aud, nonce, state string
		expires                      int64
		ok                           bool
	}{
		{"вход", issuer, "portfolio", "n1", "s1", 1100, true},
		{"адресат", issuer, "another", "n1", "s1", 1100, false},
		{"издатель", "https://other.example.test", "portfolio", "n1", "s1", 1100, false},
		{"срок", issuer, "portfolio", "n1", "s1", 900, false},
		{"корреляция", issuer, "portfolio", "n1", "s2", 1100, false},
		{"nonce", issuer, "portfolio", "n2", "s1", 1100, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := jwt.Signed(signer).Claims(map[string]any{"iss": tc.iss, "sub": "user-7", "aud": tc.aud, "exp": tc.expires, "iat": 990, "nonce": tc.nonce}).Serialize()
			if err != nil {
				t.Fatal(err)
			}
			sessions := map[login]bool{}
			handle := func() error {
				if tc.state != "s1" {
					return errors.New("state")
				}
				token, err := verifier.Verify(context.Background(), raw)
				if err != nil {
					return err
				}
				if token.Nonce != "n1" {
					return errors.New("nonce")
				}
				sessions[login{token.Issuer, token.Subject}] = true
				return nil
			}
			err = handle()
			t.Log("создано сессий", len(sessions))
			if (err == nil) != tc.ok || sessions[login{issuer, "user-7"}] != tc.ok || len(sessions) > 1 {
				t.Fatal(err, sessions)
			}
		})
	}
}
