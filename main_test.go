package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultPortMatchesDocs(t *testing.T) {
	if defaultPort != "23333" {
		t.Fatalf("defaultPort = %q", defaultPort)
	}
}

func TestParsePort(t *testing.T) {
	for _, text := range []string{"1", "23333", "65535"} {
		port, err := parsePort(text)
		if err != nil {
			t.Errorf("parsePort(%q) error = %v", text, err)
		}
		if port < 1 || port > 65535 {
			t.Errorf("parsePort(%q) = %d", text, port)
		}
	}
	for _, text := range []string{"", "0", "-1", "65536", "abc"} {
		if _, err := parsePort(text); err == nil {
			t.Errorf("parsePort(%q) succeeded", text)
		}
	}
}

func TestPanelURLAndLoopback(t *testing.T) {
	urls := map[string]string{
		"127.0.0.1": "http://127.0.0.1:23333/",
		"0.0.0.0":   "http://127.0.0.1:23333/",
		"::":        "http://[::1]:23333/",
		"::1":       "http://[::1]:23333/",
	}
	for address, want := range urls {
		if got := panelURL(address, 23333); got != want {
			t.Errorf("panelURL(%q) = %q, want %q", address, got, want)
		}
	}
	for _, address := range []string{"localhost", "127.0.0.1", "127.0.0.2", "::1"} {
		if !isLoopback(address) {
			t.Errorf("isLoopback(%q) = false", address)
		}
	}
	for _, address := range []string{"", "0.0.0.0", "192.0.2.1", "example.com"} {
		if isLoopback(address) {
			t.Errorf("isLoopback(%q) = true", address)
		}
	}
}

func TestDaemonStateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	state := daemonState{PID: os.Getpid(), Addr: "127.0.0.1", Port: 23333, Token: "secret"}
	if err := writeDaemonState(dir, state); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, pidFileName))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("state file mode = %o, want 600", info.Mode().Perm())
	}
	loaded, err := loadDaemonState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded != state {
		t.Fatalf("loaded state = %+v, want %+v", loaded, state)
	}
	if got, want := state.controlURL("reload"), "http://127.0.0.1:23333/api/admin/reload"; got != want {
		t.Fatalf("controlURL = %q, want %q", got, want)
	}
	other := state
	other.Token = "different"
	removeDaemonState(dir, other)
	if _, err := loadDaemonState(dir); err != nil {
		t.Fatalf("mismatched state was removed: %v", err)
	}
	removeDaemonState(dir, state)
	if _, err := loadDaemonState(dir); !errors.Is(err, errNotRunning) {
		t.Fatalf("load after remove error = %v", err)
	}
}
