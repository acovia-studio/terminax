package files

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func newWorkspace(t *testing.T) (*Workspace, string) {
	t.Helper()
	dir := t.TempDir()
	workspace, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workspace.Close() })
	return workspace, dir
}

func TestClean(t *testing.T) {
	valid := map[string]string{
		"":             "",
		".":            "",
		"a.txt":        "a.txt",
		"dir/file.txt": "dir/file.txt",
		"dir//a/./b":   "dir/a/b",
	}
	for input, want := range valid {
		got, err := Clean(input)
		if err != nil || got != want {
			t.Errorf("Clean(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"/etc/passwd", "..", "../x", "a/../b", "a/b/..", "bad\x00name"} {
		if _, err := Clean(input); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("Clean(%q) error = %v, want ErrInvalidPath", input, err)
		}
	}
}

func TestWorkspaceFiles(t *testing.T) {
	workspace, dir := newWorkspace(t)
	if err := workspace.Create("b.txt", false); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Create("sub", true); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Create("a.txt", false); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Write("sub/note.txt", "hello\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "sub", "note.txt")); err != nil {
		t.Fatal(err)
	}

	clean, entries, err := workspace.List("")
	if err != nil {
		t.Fatal(err)
	}
	if clean != "" || len(entries) != 3 || !entries[0].IsDir || entries[0].Name != "sub" || entries[1].Name != "a.txt" || entries[2].Name != "b.txt" {
		t.Fatalf("entries = %+v", entries)
	}
	clean, subEntries, err := workspace.List("sub")
	if err != nil || clean != "sub" || len(subEntries) != 1 || subEntries[0].Path != "sub/note.txt" {
		t.Fatalf("sub entries = %+v, err = %v", subEntries, err)
	}

	file, err := workspace.Read("sub/note.txt")
	if err != nil || file.Content != "hello\n" || file.Path != "sub/note.txt" {
		t.Fatalf("Read = %+v, %v", file, err)
	}
	if err := workspace.Write("sub/note.txt", "changed"); err != nil {
		t.Fatal(err)
	}
	file, err = workspace.Read("sub/note.txt")
	if err != nil || file.Content != "changed" {
		t.Fatalf("Read after write = %+v, %v", file, err)
	}

	if err := workspace.Rename("sub/note.txt", "sub/renamed.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.Read("sub/renamed.txt"); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Rename("sub/renamed.txt", "sub/renamed.txt"); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Rename("sub/renamed.txt", "sub/renamed.txt.bak"); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Rename("sub/renamed.txt.bak", "sub/renamed.txt"); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Create("sub/renamed.txt", false); err == nil || !errors.Is(err, os.ErrExist) {
		t.Fatalf("duplicate create error = %v", err)
	}
	if err := workspace.Rename("sub", "sub2"); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Delete("sub2"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := workspace.List("sub2"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("List deleted error = %v", err)
	}
}

func TestWorkspaceCopyDetailsAndMode(t *testing.T) {
	workspace, _ := newWorkspace(t)
	if err := workspace.Create("source.txt", false); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Write("source.txt", "payload"); err != nil {
		t.Fatal(err)
	}
	details, err := workspace.Stat("source.txt")
	if err != nil {
		t.Fatal(err)
	}
	if details.Name != "source.txt" || details.IsDir || details.Size != 7 || details.Permissions == "" {
		t.Fatalf("details = %+v", details)
	}
	if err := workspace.Copy("source.txt", "copy.txt"); err != nil {
		t.Fatal(err)
	}
	copied, err := workspace.Read("copy.txt")
	if err != nil || copied.Content != "payload" {
		t.Fatalf("copied = %+v, %v", copied, err)
	}
	if err := workspace.Copy("copy.txt", "copy.txt"); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("self copy error = %v", err)
	}
	if err := workspace.Create("tree", true); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Write("tree/inside.txt", "tree payload"); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Copy("tree", "tree-copy"); err != nil {
		t.Fatal(err)
	}
	if file, err := workspace.Read("tree-copy/inside.txt"); err != nil || file.Content != "tree payload" {
		t.Fatalf("tree copy = %+v, %v", file, err)
	}
	if err := workspace.Copy("tree", "tree/inside"); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("copy into self error = %v", err)
	}
	var archive bytes.Buffer
	if err := workspace.Zip("tree", &archive); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(archive.Bytes()), int64(archive.Len()))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range reader.File {
		if entry.Name != "inside.txt" {
			continue
		}
		found = true
		file, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		_ = file.Close()
		if err != nil || string(data) != "tree payload" {
			t.Fatalf("zip entry = %q, %v", data, err)
		}
	}
	if !found {
		t.Fatalf("zip entries = %+v", reader.File)
	}
	if err := workspace.Chmod("copy.txt", 0o600); err != nil {
		t.Fatal(err)
	}
	if details, err := workspace.Stat("copy.txt"); err != nil || details.Permissions != "600" {
		t.Fatalf("mode = %+v, %v", details, err)
	}
	file, download, err := workspace.OpenRead("copy.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if download.Size != 7 {
		t.Fatalf("download details = %+v", download)
	}
	if _, _, err := workspace.OpenRead("tree"); !errors.Is(err, ErrIsDir) {
		t.Fatalf("download dir error = %v", err)
	}
}

func TestWorkspaceGuards(t *testing.T) {
	workspace, _ := newWorkspace(t)
	if err := workspace.Write("", "x"); !errors.Is(err, ErrRoot) {
		t.Fatalf("Write root error = %v", err)
	}
	if err := workspace.Delete(""); !errors.Is(err, ErrRoot) {
		t.Fatalf("Delete root error = %v", err)
	}
	if err := workspace.Create("../escape", false); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("escape create error = %v", err)
	}
	if err := workspace.Rename("missing", "missing"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rename missing error = %v", err)
	}
	if err := workspace.Write("big.txt", string(make([]byte, MaxEditSize+1))); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("too large write error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(workspace.root.Name(), "bin.dat"), []byte{0, 1, 2}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.Read("bin.dat"); !errors.Is(err, ErrBinary) {
		t.Fatalf("binary read error = %v", err)
	}
}

func TestWorkspaceSymlinkPolicy(t *testing.T) {
	workspace, dir := newWorkspace(t)
	if err := os.WriteFile(filepath.Join(dir, "target.txt"), []byte("target"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "target.txt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target.txt", filepath.Join(dir, "link.txt")); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}

	file, err := workspace.Read("link.txt")
	if err != nil || file.Content != "target" {
		t.Fatalf("read symlink = %+v, %v", file, err)
	}
	if err := workspace.Write("link.txt", "changed"); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("write symlink error = %v", err)
	}
	if err := workspace.Copy("link.txt", "copy.txt"); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("copy symlink error = %v", err)
	}
	if err := workspace.Chmod("link.txt", 0o600); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("chmod symlink error = %v", err)
	}
	if info, err := os.Stat(filepath.Join(dir, "target.txt")); err != nil || info.Mode().Perm() != 0o644 {
		t.Fatalf("chmod followed symlink: %v, %v", info.Mode().Perm(), err)
	}

	if err := workspace.Rename("link.txt", "renamed.txt"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(filepath.Join(dir, "renamed.txt")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("rename did not move the link: %v, %v", info, err)
	}
	if err := workspace.Delete("renamed.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "renamed.txt")); !os.IsNotExist(err) {
		t.Fatalf("delete did not remove the link: %v", err)
	}

	if err := workspace.Create("tree", true); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Write("tree/file.txt", "tree"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../target.txt", filepath.Join(dir, "tree", "link.txt")); err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	if err := workspace.Zip("tree", &archive); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(archive.Bytes()), int64(archive.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range reader.File {
		if entry.Name == "link.txt" {
			t.Fatal("zip contains symlink")
		}
	}
}

func TestWorkspaceBatchTransfer(t *testing.T) {
	workspace, _ := newWorkspace(t)
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := workspace.Write(name, name); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"dest", "moved", "src"} {
		if err := workspace.Create(name, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := workspace.Create("src/nested", true); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Write("src/item.txt", "src-item"); err != nil {
		t.Fatal(err)
	}

	if err := workspace.CopyMany("", []string{"a.txt", "b.txt"}, "dest"); err != nil {
		t.Fatal(err)
	}
	if file, err := workspace.Read("dest/b.txt"); err != nil || file.Content != "b.txt" {
		t.Fatalf("batch copy = %+v, %v", file, err)
	}
	if err := workspace.CopyMany("src", []string{"item.txt"}, "src/nested"); err != nil {
		t.Fatal(err)
	}
	if file, err := workspace.Read("src/nested/item.txt"); err != nil || file.Content != "src-item" {
		t.Fatalf("relative batch copy = %+v, %v", file, err)
	}
	if err := workspace.MoveMany("dest", []string{"a.txt"}, "moved"); err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.Stat("dest/a.txt"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("moved source stat = %v", err)
	}
	if file, err := workspace.Read("moved/a.txt"); err != nil || file.Content != "a.txt" {
		t.Fatalf("batch move = %+v, %v", file, err)
	}
	if err := workspace.MoveMany("", []string{"a.txt"}, "."); err != nil {
		t.Fatalf("move to same directory = %v", err)
	}
	if err := workspace.CopyMany("", []string{"a.txt"}, "dest"); err != nil {
		t.Fatal(err)
	}
	if err := workspace.CopyMany("", []string{"a.txt"}, "dest"); !errors.Is(err, os.ErrExist) {
		t.Fatalf("duplicate copy error = %v", err)
	}
	if err := workspace.CopyMany("", []string{"a.txt"}, "a.txt"); !errors.Is(err, ErrNotDir) {
		t.Fatalf("non-directory destination error = %v", err)
	}
	if err := workspace.CopyMany("", []string{"a.txt"}, "../escape"); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("escaping destination error = %v", err)
	}
	for _, names := range [][]string{{}, {""}, {"../a.txt"}, {"a.txt", "a.txt"}, {"a/b.txt"}} {
		if err := workspace.CopyMany("", names, "dest"); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("CopyMany(%v) error = %v, want ErrInvalidPath", names, err)
		}
	}
}

func TestURLPathConversion(t *testing.T) {
	for rel, want := range map[string]string{"": "/", "other": "/other", "a/b": "/a/b"} {
		if got := URLPath(rel); got != want {
			t.Errorf("URLPath(%q) = %q, want %q", rel, got, want)
		}
	}
	for input, want := range map[string]string{"/": "", "/other": "other", "/other/": "other", "/a//b/": "a/b"} {
		got, err := ParseURLPath(input)
		if err != nil || got != want {
			t.Errorf("ParseURLPath(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"", "other", "//other", "/../up", "/a/../b", "/bad\x00name"} {
		if _, err := ParseURLPath(input); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("ParseURLPath(%q) error = %v, want ErrInvalidPath", input, err)
		}
	}
}
