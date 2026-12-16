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
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &listing); err != nil || listing.Path != "/" || len(listing.Entries) != 1 || listing.Entries[0].Name != "binary.dat" || listing.Entries[0].Path != "/binary.dat" {
		t.Fatalf("listing = %s", list.Body.String())
	}

	if recorder := perform(handler, http.MethodPost, "/api/instances/fs/files", map[string]string{"path": "/notes.txt", "kind": "file"}, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("create file = %d %s", recorder.Code, recorder.Body.String())
	}
	if recorder := perform(handler, http.MethodPost, "/api/instances/fs/files", map[string]string{"path": "/sub", "kind": "dir"}, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("create dir = %d %s", recorder.Code, recorder.Body.String())
	}
	if recorder := performRaw(handler, http.MethodPut, "/api/instances/fs/file?path=/notes.txt", "hello\n", cookie); recorder.Code != http.StatusOK {
		t.Fatalf("write = %d %s", recorder.Code, recorder.Body.String())
	}
	large := strings.Repeat("x", filepkg.MaxEditSize/2)
	if recorder := performRaw(handler, http.MethodPut, "/api/instances/fs/file?path=/large.txt", large, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("large write = %d %s", recorder.Code, recorder.Body.String())
	}
	if recorder := performRaw(handler, http.MethodPut, "/api/instances/fs/file?path=/missing/moved.txt", "moved", cookie); recorder.Code != http.StatusNotFound {
		t.Fatalf("write into missing path = %d", recorder.Code)
	}
	read := perform(handler, http.MethodGet, "/api/instances/fs/file?path=/notes.txt", nil, cookie)
	if read.Code != http.StatusOK {
		t.Fatalf("read = %d %s", read.Code, read.Body.String())
	}
	var fileResponse struct {
		File struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		} `json:"file"`
	}
	if err := json.Unmarshal(read.Body.Bytes(), &fileResponse); err != nil || fileResponse.File.Content != "hello\n" || fileResponse.File.Path != "/notes.txt" {
		t.Fatalf("read body = %s", read.Body.String())
	}
	if recorder := perform(handler, http.MethodGet, "/api/instances/fs/file?path=/binary.dat", nil, cookie); recorder.Code != http.StatusBadRequest {
		t.Fatalf("binary read = %d %s", recorder.Code, recorder.Body.String())
	}
	for _, path := range []string{"notes.txt", "/../outside"} {
		if recorder := perform(handler, http.MethodGet, "/api/instances/fs/file?path="+path, nil, cookie); recorder.Code != http.StatusBadRequest {
			t.Fatalf("invalid read %q = %d", path, recorder.Code)
		}
	}
	details := perform(handler, http.MethodGet, "/api/instances/fs/files/details?path=/notes.txt", nil, cookie)
	if details.Code != http.StatusOK {
		t.Fatalf("details = %d %s", details.Code, details.Body.String())
	}
	var detailResponse struct {
		File struct {
			Path string `json:"path"`
		} `json:"file"`
	}
	if err := json.Unmarshal(details.Body.Bytes(), &detailResponse); err != nil || detailResponse.File.Path != "/notes.txt" {
		t.Fatalf("details path = %s", details.Body.String())
	}
	if recorder := perform(handler, http.MethodPost, "/api/instances/fs/files/copy", map[string]any{"path": "/", "names": []string{"notes.txt"}, "to": "/sub"}, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("copy = %d %s", recorder.Code, recorder.Body.String())
	}
	if recorder := perform(handler, http.MethodPut, "/api/instances/fs/files/mode", map[string]string{"path": "/sub/notes.txt", "mode": "600"}, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("mode = %d %s", recorder.Code, recorder.Body.String())
	}
	if info, err := os.Stat(filepath.Join(dir, "sub", "notes.txt")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("copied mode = %v, %v", info, err)
	}
	download := perform(handler, http.MethodGet, "/api/instances/fs/files/download?path=/notes.txt", nil, cookie)
	if download.Code != http.StatusOK || download.Body.String() != "hello\n" || download.Header().Get("Content-Disposition") == "" {
		t.Fatalf("download = %d %q %q", download.Code, download.Body.String(), download.Header().Get("Content-Disposition"))
	}
	if recorder := perform(handler, http.MethodPost, "/api/instances/fs/files/rename", map[string]string{"from": "/notes.txt", "to": "/sub/notes2.txt"}, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("rename = %d %s", recorder.Code, recorder.Body.String())
	}
	subList := perform(handler, http.MethodGet, "/api/instances/fs/files?path=/sub", nil, cookie)
	if subList.Code != http.StatusOK {
		t.Fatalf("list sub = %d", subList.Code)
	}
	if err := json.Unmarshal(subList.Body.Bytes(), &listing); err != nil || listing.Path != "/sub" {
		t.Fatalf("sub listing = %s", subList.Body.String())
	}
	archive := perform(handler, http.MethodGet, "/api/instances/fs/files/download?path=/sub", nil, cookie)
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
	if recorder := perform(handler, http.MethodDelete, "/api/instances/fs/files?path=/sub", nil, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", recorder.Code, recorder.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "sub")); !os.IsNotExist(err) {
		t.Fatalf("sub still exists: %v", err)
	}
}

func TestFileBatchTransferAPI(t *testing.T) {
	server, _ := newTestServer(t)
	dir := t.TempDir()
	if _, err := server.App.Manager.Create(core.Instance{Name: "fs", StartCommand: "true", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"dest", "moved"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	login := perform(server.Handler(), http.MethodPost, "/api/login", map[string]string{"username": "admin", "password": "correct horse"})
	cookie := sessionCookie(login)
	handler := server.Handler()

	copy := perform(handler, http.MethodPost, "/api/instances/fs/files/copy", map[string]any{
		"path": "/", "names": []string{"a.txt", "b.txt"}, "to": "/dest/",
	}, cookie)
	if copy.Code != http.StatusOK {
		t.Fatalf("batch copy = %d %s", copy.Code, copy.Body.String())
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		if data, err := os.ReadFile(filepath.Join(dir, "dest", name)); err != nil || string(data) != name {
			t.Fatalf("copied %s = %q, %v", name, data, err)
		}
	}

	move := perform(handler, http.MethodPost, "/api/instances/fs/files/move", map[string]any{
		"path": "/dest", "names": []string{"a.txt"}, "to": "/moved",
	}, cookie)
	if move.Code != http.StatusOK {
		t.Fatalf("batch move = %d %s", move.Code, move.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "dest", "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("moved source still exists: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "moved", "a.txt")); err != nil || string(data) != "a.txt" {
		t.Fatalf("moved file = %q, %v", data, err)
	}

	if bad := perform(handler, http.MethodPost, "/api/instances/fs/files/copy", map[string]any{"path": "/", "names": []string{"../a.txt"}, "to": "/dest"}, cookie); bad.Code != http.StatusBadRequest {
		t.Fatalf("invalid name = %d %s", bad.Code, bad.Body.String())
	}
	if bad := perform(handler, http.MethodPost, "/api/instances/fs/files/move", map[string]any{"path": "/", "names": []string{}, "to": "/dest"}, cookie); bad.Code != http.StatusBadRequest {
		t.Fatalf("empty names = %d %s", bad.Code, bad.Body.String())
	}
	if bad := perform(handler, http.MethodPost, "/api/instances/fs/files/move", map[string]any{"path": "dest", "names": []string{"a.txt"}, "to": "/moved"}, cookie); bad.Code != http.StatusBadRequest {
		t.Fatalf("non-URL path = %d %s", bad.Code, bad.Body.String())
	}
}
