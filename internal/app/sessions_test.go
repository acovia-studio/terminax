package app

import (
	"testing"
	"time"
)

func TestLoginLimiter(t *testing.T) {
	now := time.Unix(1000, 0)
	sessions := NewSessions(nil)
	sessions.now = func() time.Time { return now }
	for i := 0; i < LoginFailureLimit; i++ {
		if !sessions.Attempt("192.0.2.1") {
			t.Fatalf("blocked after %d attempts", i)
		}
	}
	if sessions.Attempt("192.0.2.1") {
		t.Fatal("attempt allowed after limit")
	}
	if !sessions.Attempt("192.0.2.2") {
		t.Fatal("other address was blocked")
	}
	sessions.ClearFailures("192.0.2.1")
	if !sessions.Attempt("192.0.2.1") {
		t.Fatal("ClearFailures did not reset the address")
	}
	for i := 0; i < LoginFailureLimit-1; i++ {
		sessions.Attempt("192.0.2.1")
	}
	now = now.Add(LoginFailureWindow + time.Second)
	if !sessions.Attempt("192.0.2.1") {
		t.Fatal("still blocked after window")
	}
}
