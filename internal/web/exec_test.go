package web

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"acovia.net/terminax/internal/core"
)

func TestExecSessionOutlivesRequest(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell commands are unix-only")
	}
	server, _ := newTestServer(t)
	defer server.App.Exec.Close()
	directory := t.TempDir()
	if _, err := server.App.Manager.Create(core.Instance{Name: "exec", StartCommand: "true", WorkingDir: directory}); err != nil {
		t.Fatal(err)
	}
	login := perform(server.Handler(), http.MethodPost, "/api/login", map[string]string{"username": "admin", "password": "correct horse"})
	cookie := sessionCookie(login)
	if cookie == nil {
		t.Fatal("login did not set a cookie")
	}

	start := perform(server.Handler(), http.MethodPost, "/api/instances/exec/exec", map[string]string{
		"command": `sh -c 'echo first; sleep 0.2; echo second'`,
	}, cookie)
	if start.Code != http.StatusOK {
		t.Fatalf("start = %d %s", start.Code, start.Body.String())
	}
	var started struct {
		Job struct {
			Running bool `json:"running"`
		} `json:"job"`
	}
	if err := json.Unmarshal(start.Body.Bytes(), &started); err != nil || !started.Job.Running {
		t.Fatalf("start body = %s", start.Body.String())
	}

	deadline := time.Now().Add(3 * time.Second)
	lines := map[string]bool{}
	finished := false
	for time.Now().Before(deadline) {
		poll := perform(server.Handler(), http.MethodGet, "/api/instances/exec/exec?after=0", nil, cookie)
		if poll.Code != http.StatusOK {
			t.Fatalf("poll = %d %s", poll.Code, poll.Body.String())
		}
		var response struct {
			Job *struct {
				Running bool `json:"running"`
				Lines   []struct {
					Text string `json:"text"`
				} `json:"lines"`
			} `json:"job"`
		}
		if err := json.Unmarshal(poll.Body.Bytes(), &response); err != nil || response.Job == nil {
			t.Fatalf("poll body = %s", poll.Body.String())
		}
		for _, line := range response.Job.Lines {
			lines[line.Text] = true
		}
		if !response.Job.Running {
			finished = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !finished || !lines["first"] || !lines["second"] {
		t.Fatalf("finished=%v lines=%v", finished, lines)
	}

	clear := perform(server.Handler(), http.MethodPost, "/api/instances/exec/exec/clear", nil, cookie)
	if clear.Code != http.StatusOK {
		t.Fatalf("clear = %d %s", clear.Code, clear.Body.String())
	}
	poll := perform(server.Handler(), http.MethodGet, "/api/instances/exec/exec?after=0", nil, cookie)
	var cleared struct {
		Job *struct {
			Lines []struct {
				Text string `json:"text"`
			} `json:"lines"`
		} `json:"job"`
	}
	if err := json.Unmarshal(poll.Body.Bytes(), &cleared); err != nil || cleared.Job == nil || len(cleared.Job.Lines) != 0 {
		t.Fatalf("poll after clear = %s", poll.Body.String())
	}

	missing := perform(server.Handler(), http.MethodPost, "/api/instances/missing/exec/clear", nil, cookie)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("clear missing = %d %s", missing.Code, missing.Body.String())
	}

	if _, err := server.App.Manager.Create(core.Instance{Name: "nodir", StartCommand: "true", WorkingDir: filepath.Join(directory, "missing")}); err != nil {
		t.Fatal(err)
	}
	badDir := perform(server.Handler(), http.MethodPost, "/api/instances/nodir/exec", map[string]string{"command": "echo hi"}, cookie)
	if badDir.Code != http.StatusBadRequest || !strings.Contains(badDir.Body.String(), "working directory not found") {
		t.Fatalf("exec in missing directory = %d %s", badDir.Code, badDir.Body.String())
	}
}
