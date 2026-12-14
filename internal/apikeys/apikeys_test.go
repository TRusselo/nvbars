package apikeys

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateCheckDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys.json")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	k, secret, err := st.Create("unraid widget", Read)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(secret, Prefix) || len(secret) < 40 || !strings.HasPrefix(secret, k.Hint) {
		t.Fatalf("secret %q hint %q", secret, k.Hint)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), secret) {
		t.Fatal("secret stored in plain text")
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}

	again, _ := Open(path)
	got, ok := again.Check(secret)
	if !ok || got.Name != "unraid widget" || got.Hash != "" || got.LastUsed.IsZero() {
		t.Fatalf("check after reopen: %+v %v", got, ok)
	}
	if _, ok := again.Check(secret + "x"); ok {
		t.Fatal("wrong secret accepted")
	}
	if _, ok := again.Check("Bearer " + secret); ok {
		t.Fatal("unprefixed accepted")
	}
	if l := again.List(); len(l) != 1 || l[0].Hash != "" {
		t.Fatalf("list %+v", l)
	}
	if err := again.Delete(k.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := again.Check(secret); ok {
		t.Fatal("revoked key accepted")
	}
	third, _ := Open(path)
	if len(third.List()) != 0 {
		t.Fatal("revoke not saved")
	}
}

func TestScopes(t *testing.T) {
	if !(Key{Scope: Actions}).Allows(Read) || (Key{Scope: Read}).Allows(Actions) {
		t.Fatal("scope rules")
	}
	st, _ := Open("")
	if _, _, err := st.Create("x", "admin"); err == nil {
		t.Fatal("unknown scope accepted")
	}
	if _, _, err := st.Create("  ", Read); err == nil {
		t.Fatal("empty name accepted")
	}
}
