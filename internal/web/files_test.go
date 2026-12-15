package web

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"acovia.net/terminax/internal/auth"
	"acovia.net/terminax/internal/core"
	filepkg "acovia.net/terminax/internal/files"
)

func performRaw(handler http.Handler, method, target, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.RemoteAddr = "192.0.2.1:1234"
	for _, cookie := range cookies {
		if cookie != nil {
			request.AddCookie(cookie)
		}
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestFileAPI(t *testing.T) {
	server, _ := newTestServer(t)
	dir := t.TempDir()
	if _, err := server.App.Manager.Create(core.Instance{Name: "fs", StartCommand: "true", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "binary.dat"), []byte{0, 1, 2}, 0o644); err != nil {
		t.Fatal(err)
	}
	login := perform(server.Handler(), http.MethodPost, "/api/login", map[string]string{"username": "admin", "password": "correct horse"})
	cookie := sessionCookie(login)
	if cookie == nil {
		t.Fatal("login did not set a session cookie")
	}
	handler := server.Handler()

	list := perform(handler, http.MethodGet, "/api/instances/fs/files", nil, cookie)
	if list.Code != http.StatusOK {
		t.Fatalf("list = %d %s", list.Code, list.Body.String())
	}
	var listing struct {
		Path    string `json:"path"`
		Entries []struct {
			Name  string `json:"name"`
			IsDir bool   `json:"is_dir"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &listing); err != nil || listing.Path != "" || len(listing.Entries) != 1 || listing.Entries[0].Name != "binary.dat" {
		t.Fatalf("listing = %s", list.Body.String())
	}

	if recorder := perform(handler, http.MethodPost, "/api/instances/fs/files", map[string]string{"path": "notes.txt", "kind": "file"}, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("create file = %d %s", recorder.Code, recorder.Body.String())
	}
	if recorder := perform(handler, http.MethodPost, "/api/instances/fs/files", map[string]string{"path": "sub", "kind": "dir"}, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("create dir = %d %s", recorder.Code, recorder.Body.String())
	}
	if recorder := performRaw(handler, http.MethodPut, "/api/instances/fs/file?path=notes.txt", "hello\n", cookie); recorder.Code != http.StatusOK {
		t.Fatalf("write = %d %s", recorder.Code, recorder.Body.String())
	}
	large := strings.Repeat("x", filepkg.MaxEditSize/2)
	if recorder := performRaw(handler, http.MethodPut, "/api/instances/fs/file?path=large.txt", large, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("large write = %d %s", recorder.Code, recorder.Body.String())
	}
	if recorder := performRaw(handler, http.MethodPut, "/api/instances/fs/file?path=missing/moved.txt", "moved", cookie); recorder.Code != http.StatusNotFound {
		t.Fatalf("write into missing path = %d", recorder.Code)
	}
	read := perform(handler, http.MethodGet, "/api/instances/fs/file?path=notes.txt", nil, cookie)
	if read.Code != http.StatusOK {
		t.Fatalf("read = %d %s", read.Code, read.Body.String())
	}
	var fileResponse struct {
		File struct {
			Content string `json:"content"`
		} `json:"file"`
	}
	if err := json.Unmarshal(read.Body.Bytes(), &fileResponse); err != nil || fileResponse.File.Content != "hello\n" {
		t.Fatalf("read body = %s", read.Body.String())
	}
	if recorder := perform(handler, http.MethodGet, "/api/instances/fs/file?path=binary.dat", nil, cookie); recorder.Code != http.StatusBadRequest {
		t.Fatalf("binary read = %d %s", recorder.Code, recorder.Body.String())
	}
	if recorder := perform(handler, http.MethodGet, "/api/instances/fs/file?path=../outside", nil, cookie); recorder.Code != http.StatusBadRequest {
		t.Fatalf("traversal read = %d", recorder.Code)
	}
	details := perform(handler, http.MethodGet, "/api/instances/fs/files/details?path=notes.txt", nil, cookie)
	if details.Code != http.StatusOK {
		t.Fatalf("details = %d %s", details.Code, details.Body.String())
	}
	if recorder := perform(handler, http.MethodPost, "/api/instances/fs/files/copy", map[string]string{"from": "notes.txt", "to": "sub/copy.txt"}, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("copy = %d %s", recorder.Code, recorder.Body.String())
	}
	if recorder := perform(handler, http.MethodPut, "/api/instances/fs/files/mode", map[string]string{"path": "sub/copy.txt", "mode": "600"}, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("mode = %d %s", recorder.Code, recorder.Body.String())
	}
	if info, err := os.Stat(filepath.Join(dir, "sub", "copy.txt")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("copied mode = %v, %v", info, err)
	}
	download := perform(handler, http.MethodGet, "/api/instances/fs/files/download?path=notes.txt", nil, cookie)
	if download.Code != http.StatusOK || download.Body.String() != "hello\n" || download.Header().Get("Content-Disposition") == "" {
		t.Fatalf("download = %d %q %q", download.Code, download.Body.String(), download.Header().Get("Content-Disposition"))
	}
	if recorder := perform(handler, http.MethodPost, "/api/instances/fs/files/rename", map[string]string{"from": "notes.txt", "to": "sub/notes.txt"}, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("rename = %d %s", recorder.Code, recorder.Body.String())
	}
	if recorder := perform(handler, http.MethodGet, "/api/instances/fs/files?path=sub", nil, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("list sub = %d", recorder.Code)
	}
	archive := perform(handler, http.MethodGet, "/api/instances/fs/files/download?path=sub", nil, cookie)
	if archive.Code != http.StatusOK || archive.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("directory download = %d %q", archive.Code, archive.Header().Get("Content-Type"))
	}
	reader, err := zip.NewReader(bytes.NewReader(archive.Body.Bytes()), int64(archive.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(reader.File) < 2 {
		t.Fatalf("zip entries = %+v", reader.File)
	}
	if recorder := perform(handler, http.MethodDelete, "/api/instances/fs/files?path=sub", nil, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", recorder.Code, recorder.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "sub")); !os.IsNotExist(err) {
		t.Fatalf("sub still exists: %v", err)
	}
}

func TestFileWriteConfigReloads(t *testing.T) {
	server, _ := newTestServer(t)
	dataDir := server.App.DataDir
	if _, err := server.App.Manager.Create(core.Instance{Name: "cfg", StartCommand: "true", WorkingDir: dataDir}); err != nil {
		t.Fatal(err)
	}
	handler := server.Handler()
	login := perform(handler, http.MethodPost, "/api/login", map[string]string{"username": "admin", "password": "correct horse"})
	cookie := sessionCookie(login)
	if cookie == nil {
		t.Fatal("login failed")
	}

	// Saving auth.json must reload credentials immediately.
	authPath := filepath.Join(dataDir, auth.FileName)
	originalAuth, err := os.ReadFile(authPath)
	if err != nil {
		t.Fatal(err)
	}
	var users map[string]auth.User
	if err := json.Unmarshal(originalAuth, &users); err != nil {
		t.Fatal(err)
	}
	users["second"] = users["admin"]
	updatedAuth, err := json.Marshal(users)
	if err != nil {
		t.Fatal(err)
	}
	if recorder := performRaw(handler, http.MethodPut, "/api/instances/cfg/file?path=auth.json", string(updatedAuth), cookie); recorder.Code != http.StatusOK {
		t.Fatalf("write auth.json = %d %s", recorder.Code, recorder.Body.String())
	}
	if recorder := perform(handler, http.MethodPost, "/api/login", map[string]string{"username": "second", "password": "correct horse"}); recorder.Code != http.StatusOK {
		t.Fatalf("login with user from saved auth.json = %d %s", recorder.Code, recorder.Body.String())
	}

	// An invalid auth.json is rejected and the previous file restored.
	before, err := os.ReadFile(authPath)
	if err != nil {
		t.Fatal(err)
	}
	if recorder := performRaw(handler, http.MethodPut, "/api/instances/cfg/file?path=auth.json", "{broken", cookie); recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid auth.json write = %d %s", recorder.Code, recorder.Body.String())
	}
	after, err := os.ReadFile(authPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("invalid auth.json was not reverted: %q", after)
	}
	if recorder := perform(handler, http.MethodPost, "/api/login", map[string]string{"username": "second", "password": "correct horse"}); recorder.Code != http.StatusOK {
		t.Fatalf("login after reverted auth.json = %d", recorder.Code)
	}

	// Saving instances.json must apply the new instance list immediately.
	instancesPath := filepath.Join(dataDir, core.InstancesFileName)
	originalInstances, err := os.ReadFile(instancesPath)
	if err != nil {
		t.Fatal(err)
	}
	var disk struct {
		Instances []core.Instance `json:"instances"`
	}
	if err := json.Unmarshal(originalInstances, &disk); err != nil {
		t.Fatal(err)
	}
	disk.Instances = append(disk.Instances, core.Instance{Name: "hot", StartCommand: "true", WorkingDir: dataDir})
	updatedInstances, err := json.Marshal(disk)
	if err != nil {
		t.Fatal(err)
	}
	if recorder := performRaw(handler, http.MethodPut, "/api/instances/cfg/file?path=instances.json", string(updatedInstances), cookie); recorder.Code != http.StatusOK {
		t.Fatalf("write instances.json = %d %s", recorder.Code, recorder.Body.String())
	}
	state := perform(handler, http.MethodGet, "/api/state", nil, cookie)
	if state.Code != http.StatusOK || !strings.Contains(state.Body.String(), `"name":"hot"`) {
		t.Fatalf("state after instances.json save = %d %s", state.Code, state.Body.String())
	}

	// An invalid instances.json is rejected, reverted and leaves state intact.
	beforeInstances, err := os.ReadFile(instancesPath)
	if err != nil {
		t.Fatal(err)
	}
	if recorder := performRaw(handler, http.MethodPut, "/api/instances/cfg/file?path=instances.json", "{broken", cookie); recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid instances.json write = %d %s", recorder.Code, recorder.Body.String())
	}
	afterInstances, err := os.ReadFile(instancesPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterInstances) != string(beforeInstances) {
		t.Fatalf("invalid instances.json was not reverted")
	}
	state = perform(handler, http.MethodGet, "/api/state", nil, cookie)
	if state.Code != http.StatusOK || !strings.Contains(state.Body.String(), `"name":"hot"`) {
		t.Fatalf("state after reverted instances.json = %d %s", state.Code, state.Body.String())
	}
}
