package auth

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	store := NewStore(t.TempDir())
	store.iterations = 1000
	return store
}

func TestStoreRoundTrip(t *testing.T) {
	store := testStore(t)
	if _, err := store.Load(); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("Load before SetPassword: err = %v", err)
	}
	if err := store.SetPassword(" admin ", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetPassword("bob", "another password"); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(filepath.Join(store.dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("auth.json mode = %o, want 600", mode)
	}
	raw, err := os.ReadFile(filepath.Join(store.dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "correct horse battery") || strings.Contains(string(raw), "another password") {
		t.Fatal("auth.json contains a plaintext password")
	}

	users, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 2 {
		t.Fatalf("users = %+v", users)
	}
	names, err := store.Users()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(names, []string{"admin", "bob"}) {
		t.Fatalf("Users() = %v", names)
	}

	if _, ok, err := store.Authenticate("admin", "correct horse battery"); err != nil || !ok {
		t.Fatalf("admin login: ok=%v err=%v", ok, err)
	}
	if _, ok, err := store.Authenticate(" admin ", "correct horse battery"); err != nil || !ok {
		t.Fatalf("spaced admin login: ok=%v err=%v", ok, err)
	}
	if _, ok, err := store.Authenticate("bob", "another password"); err != nil || !ok {
		t.Fatalf("bob login: ok=%v err=%v", ok, err)
	}
	if _, ok, err := store.Authenticate("root", "correct horse battery"); err != nil || ok {
		t.Fatalf("unknown login: ok=%v err=%v", ok, err)
	}
	if _, ok, err := store.Authenticate("admin", "another password"); err != nil || ok {
		t.Fatalf("cross-user login: ok=%v err=%v", ok, err)
	}
	if _, ok, err := store.Authenticate("admin", strings.Repeat("x", MaxPasswordLength+1)); err != nil || ok {
		t.Fatalf("oversized password: ok=%v err=%v", ok, err)
	}
}

func TestStoreRejectsBadInput(t *testing.T) {
	store := testStore(t)
	cases := []struct {
		username string
		password string
		want     error
	}{
		{"", "long enough", ErrInvalidUsername},
		{"   ", "long enough", ErrInvalidUsername},
		{strings.Repeat("a", MaxUsernameLength+1), "long enough", ErrInvalidUsername},
		{"bad\x00name", "long enough", ErrInvalidUsername},
		{"admin", "short", ErrInvalidPassword},
		{"admin", strings.Repeat("x", MaxPasswordLength+1), ErrInvalidPassword},
	}
	for _, test := range cases {
		err := store.SetPassword(test.username, test.password)
		if !errors.Is(err, test.want) {
			t.Errorf("SetPassword(%q) error = %v, want %v", test.username, err, test.want)
		}
	}
	if _, err := store.Load(); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("invalid input wrote auth.json: %v", err)
	}
}

func TestPasswordChangeRotatesSaltAndFingerprint(t *testing.T) {
	store := testStore(t)
	if err := store.SetPassword("admin", "first password"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetPassword("bob", "bob password"); err != nil {
		t.Fatal(err)
	}
	first, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetPassword("admin", "second password"); err != nil {
		t.Fatal(err)
	}
	second, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if first["admin"].Salt == second["admin"].Salt {
		t.Fatal("salt did not change")
	}
	if first["admin"].Fingerprint() == second["admin"].Fingerprint() {
		t.Fatal("admin fingerprint did not change")
	}
	if first["bob"] != second["bob"] {
		t.Fatal("changing admin modified bob")
	}
	if _, ok, _ := store.Authenticate("admin", "first password"); ok {
		t.Fatal("old password is still accepted")
	}
	if _, ok, _ := store.Authenticate("admin", "second password"); !ok {
		t.Fatal("new password is rejected")
	}
}

func TestLoadRejectsBrokenFile(t *testing.T) {
	store := testStore(t)
	if err := os.WriteFile(filepath.Join(store.dir, FileName), []byte(`{"admin":{"password_hash":"bad","salt":"bad","iterations":1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); err == nil || errors.Is(err, ErrNotConfigured) {
		t.Fatalf("Load error = %v", err)
	}
}

func TestReloadPicksUpExternalChanges(t *testing.T) {
	dir := t.TempDir()
	first := NewStore(dir)
	first.iterations = 1000
	if err := first.SetPassword("admin", "first password"); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Load(); err != nil {
		t.Fatal(err)
	}
	second := NewStore(dir)
	second.iterations = 1000
	if err := second.SetPassword("admin", "second password"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := first.Authenticate("admin", "second password"); ok {
		t.Fatal("cached store saw disk change before Reload")
	}
	if _, err := first.Reload(); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := first.Authenticate("admin", "second password"); !ok {
		t.Fatal("Reload did not pick up new password")
	}
}

func TestDeleteUserKeepsOthers(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	store.iterations = 1000
	if err := store.SetPassword("admin", "admin password"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetPassword("guest", "guest password"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteUser("admin"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.Authenticate("admin", "admin password"); err != nil || ok {
		t.Fatalf("deleted user still authenticates: ok=%v err=%v", ok, err)
	}
	if _, ok, err := store.Authenticate("guest", "guest password"); err != nil || !ok {
		t.Fatalf("remaining user broken: ok=%v err=%v", ok, err)
	}
	if err := store.DeleteUser("missing"); err == nil {
		t.Fatal("deleting missing user should fail")
	}
}

func TestReloadFailureKeepsCachedUsers(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	store.iterations = 1000
	if err := store.SetPassword("admin", "good password"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`not json`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Reload(); err == nil {
		t.Fatal("Reload accepted malformed auth.json")
	}
	if _, ok, err := store.Authenticate("admin", "good password"); err != nil || !ok {
		t.Fatalf("cached user lost after failed reload: ok=%v err=%v", ok, err)
	}
}

func TestReloadClearsCacheWhenFileRemoved(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	store.iterations = 1000
	if err := store.SetPassword("admin", "good password"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, FileName)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Reload(); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("Reload after removal error = %v, want ErrNotConfigured", err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("cached users survived removal: %v", err)
	}
	if _, ok, err := store.Authenticate("admin", "good password"); err != nil || ok {
		t.Fatalf("removed store still authenticates: ok=%v err=%v", ok, err)
	}
}
