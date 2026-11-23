package identity

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"
)

type permission struct {
	account, scope string
	expires        time.Time
}
type keys map[[32]byte]permission

func (k keys) issue(p permission) (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	secret := hex.EncodeToString(buf[:])
	k[sha256.Sum256([]byte(secret))] = p
	return secret, nil
}
func (k keys) status(token, account, scope string, now time.Time) int {
	p, ok := k[sha256.Sum256([]byte(token))]
	if !ok || !now.Before(p.expires) {
		return 401
	}
	if p.account != account || p.scope != scope {
		return 403
	}
	return 200
}
func TestRotateLoader(t *testing.T) {
	now := time.Unix(1000, 0)
	existing := keys{}
	grant := permission{"P1", "imports:write", now.Add(time.Hour)}
	old, err := existing.issue(grant)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := existing.issue(grant)
	if err != nil {
		t.Fatal(err)
	}
	check := func(name, token, account, scope string, at time.Time, want int) {
		t.Helper()
		got := existing.status(token, account, scope, at)
		t.Log(name, got)
		if got != want {
			t.Fatal(name, got, want)
		}
	}
	check("до переключения", old, "P1", "imports:write", now, 200)
	check("новый ключ", fresh, "P1", "imports:write", now, 200)
	delete(existing, sha256.Sum256([]byte(old)))
	check("отозван", old, "P1", "imports:write", now, 401)
	check("после переключения", fresh, "P1", "imports:write", now, 200)
	check("чужой счёт", fresh, "P2", "imports:write", now, 403)
	check("другая область", fresh, "P1", "admin", now, 403)
	check("истёк", fresh, "P1", "imports:write", grant.expires, 401)
}
