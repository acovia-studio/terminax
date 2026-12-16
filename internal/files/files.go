// Package files provides safe file access inside an instance workspace.
package files

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxEditSize is the largest text file the editor will load or save.
const MaxEditSize = 2 << 20

var (
	// ErrInvalidPath means a relative path is empty, absolute or escapes the root.
	ErrInvalidPath = errors.New("invalid path")
	// ErrNotDir means an operation required a directory but the path is not one.
	ErrNotDir = errors.New("path is not a directory")
	// ErrRoot means the operation cannot modify the workspace root itself.
	ErrRoot = errors.New("cannot modify the workspace root")
	// ErrTooLarge means a file exceeds MaxEditSize.
	ErrTooLarge = errors.New("file is larger than 2 MiB")
	// ErrBinary means a file is not valid UTF-8 text.
	ErrBinary = errors.New("binary files cannot be edited")
	// ErrIsDir means a file operation was attempted on a directory.
	ErrIsDir = errors.New("path is a directory")
)

// Entry is one item in a directory listing.
type Entry struct {
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	IsDir    bool      `json:"is_dir"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

// File is the editable text content of one workspace file.
type File struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Size    int64  `json:"size"`
}

// Details describes one entry without loading its contents.
type Details struct {
	Name        string    `json:"name"`
	Path        string    `json:"path"`
	IsDir       bool      `json:"is_dir"`
	Size        int64     `json:"size"`
	Modified    time.Time `json:"modified"`
	Permissions string    `json:"permissions"`
}

// Workspace confines all operations to one root directory. Read-only
// operations follow symlinks that stay inside the root; content and permission
// changes reject them. Rename and Delete act on the link itself.
type Workspace struct {
	root *os.Root
}

// Open binds a workspace to dir.
func Open(dir string) (*Workspace, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Workspace{root: root}, nil
}

// Close releases the root handle.
func (w *Workspace) Close() error {
	return w.root.Close()
}

// Clean validates a slash-separated relative path and normalizes it. The
// workspace root is "".
func Clean(rel string) (string, error) {
	rel = strings.ReplaceAll(rel, "\\", "/")
	if strings.ContainsRune(rel, 0) {
		return "", ErrInvalidPath
	}
	if rel == "" || rel == "." {
		return "", nil
	}
	if strings.HasPrefix(rel, "/") {
		return "", ErrInvalidPath
	}
	for _, part := range strings.Split(rel, "/") {
		if part == ".." {
			return "", ErrInvalidPath
		}
	}
	clean := path.Clean(rel)
	if clean == "." {
		return "", nil
	}
	osPath := filepath.FromSlash(clean)
	if filepath.IsAbs(osPath) || filepath.VolumeName(osPath) != "" {
		return "", ErrInvalidPath
	}
	return clean, nil
}

func rootPath(rel string) string {
	if rel == "" {
		return "."
	}
	return filepath.FromSlash(rel)
}

func join(rel, name string) string {
	if rel == "" {
		return name
	}
	return rel + "/" + name
}

// URLPath formats an internal workspace path for URLs: root is "/" and any
// other path starts with "/".
func URLPath(rel string) string {
	if rel == "" {
		return "/"
	}
	return "/" + rel
}

// ParseURLPath converts a URL-style workspace path ("/" or "/other") into the
// internal path used by Workspace. Trailing slashes are normalized.
func ParseURLPath(value string) (string, error) {
	if value == "/" {
		return "", nil
	}
	if !strings.HasPrefix(value, "/") {
		return "", fmt.Errorf("%w: path must start with /", ErrInvalidPath)
	}
	return Clean(strings.TrimPrefix(value, "/"))
}

// List returns the normalized directory path and its entries sorted with
// directories first.
func cleanNonRoot(rel string) (string, error) {
	clean, err := Clean(rel)
	if err != nil {
		return "", err
	}
	if clean == "" {
		return "", ErrRoot
	}
	return clean, nil
}

func cleanPair(from, to string) (string, string, error) {
	source, err := Clean(from)
	if err != nil {
		return "", "", err
	}
	destination, err := Clean(to)
	if err != nil {
		return "", "", err
	}
	if source == "" || destination == "" {
		return "", "", ErrRoot
	}
	return source, destination, nil
}

func (w *Workspace) ensureAbsent(rel string) error {
	if _, err := w.root.Lstat(rootPath(rel)); err == nil {
		return os.ErrExist
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (w *Workspace) List(rel string) (string, []Entry, error) {
	clean, err := Clean(rel)
	if err != nil {
		return "", nil, err
	}
	file, err := w.root.Open(rootPath(clean))
	if err != nil {
		return "", nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", nil, err
	}
	if !info.IsDir() {
		return "", nil, ErrIsDir
	}
	items, err := file.ReadDir(-1)
	if err != nil {
		return "", nil, err
	}
	entries := make([]Entry, 0, len(items))
	for _, item := range items {
		name := item.Name()
		entryPath := join(clean, name)
		info, err := item.Info()
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if target, err := w.root.Stat(rootPath(entryPath)); err == nil {
				info = target
			}
		}
		entries = append(entries, Entry{
			Name:     name,
			Path:     entryPath,
			IsDir:    info.IsDir(),
			Size:     info.Size(),
			Modified: info.ModTime(),
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		left := strings.ToLower(entries[i].Name)
		right := strings.ToLower(entries[j].Name)
		if left == right {
			return entries[i].Name < entries[j].Name
		}
		return left < right
	})
	return clean, entries, nil
}

// Read loads one editable text file.
func (w *Workspace) Read(rel string) (File, error) {
	clean, err := Clean(rel)
	if err != nil {
		return File{}, err
	}
	if clean == "" {
		return File{}, ErrIsDir
	}
	file, err := w.root.Open(rootPath(clean))
	if err != nil {
		return File{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return File{}, err
	}
	if info.IsDir() {
		return File{}, ErrIsDir
	}
	if info.Size() > MaxEditSize {
		return File{}, ErrTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxEditSize+1))
	if err != nil {
		return File{}, err
	}
	if len(data) > MaxEditSize {
		return File{}, ErrTooLarge
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return File{}, ErrBinary
	}
	return File{Path: clean, Content: string(data), Size: int64(len(data))}, nil
}

// Stat returns metadata for one entry without reading it.
func (w *Workspace) Stat(rel string) (Details, error) {
	clean, err := Clean(rel)
	if err != nil {
		return Details{}, err
	}
	info, err := w.root.Stat(rootPath(clean))
	if err != nil {
		return Details{}, err
	}
	return details(clean, info), nil
}

// OpenRead opens a file for download without text or size restrictions.
func (w *Workspace) OpenRead(rel string) (*os.File, Details, error) {
	clean, err := Clean(rel)
	if err != nil {
		return nil, Details{}, err
	}
	if clean == "" {
		return nil, Details{}, ErrIsDir
	}
	file, err := w.root.Open(rootPath(clean))
	if err != nil {
		return nil, Details{}, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, Details{}, err
	}
	if info.IsDir() {
		_ = file.Close()
		return nil, Details{}, ErrIsDir
	}
	return file, details(clean, info), nil
}

// Zip streams a directory tree as a compressed ZIP archive.
func (w *Workspace) Zip(rel string, target io.Writer) error {
	clean, err := Clean(rel)
	if err != nil {
		return err
	}
	start := clean
	if start == "" {
		start = "."
	}
	filesystem := w.root.FS()
	archive := zip.NewWriter(target)
	walkErr := fs.WalkDir(filesystem, start, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == start {
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		relative := name
		if clean != "" {
			relative = strings.TrimPrefix(name, clean+"/")
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = relative
		header.Method = zip.Deflate
		if entry.IsDir() {
			header.Name += "/"
			_, err = archive.CreateHeader(header)
			return err
		}
		file, err := filesystem.Open(name)
		if err != nil {
			return err
		}
		writer, err := archive.CreateHeader(header)
		if err != nil {
			_ = file.Close()
			return err
		}
		_, copyErr := io.Copy(writer, file)
		closeErr := file.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	if walkErr != nil {
		return walkErr
	}
	return archive.Close()
}

// Chmod changes the permission bits of one entry. Symlinks are rejected so a
// workspace link cannot change the mode of its target.
func (w *Workspace) Chmod(rel string, mode os.FileMode) error {
	clean, err := cleanNonRoot(rel)
	if err != nil {
		return err
	}
	info, err := w.root.Lstat(rootPath(clean))
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: symlink permissions cannot be changed", ErrInvalidPath)
	}
	return w.root.Chmod(rootPath(clean), mode.Perm())
}

// CopyMany copies named entries from dir into directory to, keeping their names.
func (w *Workspace) CopyMany(dir string, names []string, to string) error {
	return w.transfer(dir, names, to, false)
}

// MoveMany moves named entries from dir into directory to, keeping their names.
func (w *Workspace) MoveMany(dir string, names []string, to string) error {
	return w.transfer(dir, names, to, true)
}

func (w *Workspace) transfer(dir string, names []string, to string, move bool) error {
	sourceDir, err := Clean(dir)
	if err != nil {
		return err
	}
	destDir, err := Clean(to)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return fmt.Errorf("%w: no entries selected", ErrInvalidPath)
	}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) {
			return fmt.Errorf("%w: invalid entry name", ErrInvalidPath)
		}
		if seen[name] {
			return fmt.Errorf("%w: duplicate entry name", ErrInvalidPath)
		}
		seen[name] = true
	}
	info, err := w.root.Stat(rootPath(destDir))
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return ErrNotDir
	}
	for _, name := range names {
		source := join(sourceDir, name)
		destination := join(destDir, name)
		if move {
			if err := w.Rename(source, destination); err != nil {
				return err
			}
		} else if err := w.Copy(source, destination); err != nil {
			return err
		}
	}
	return nil
}

// Copy copies a file or directory tree inside the workspace.
func (w *Workspace) Copy(from, to string) error {
	source, destination, err := cleanPair(from, to)
	if err != nil {
		return err
	}
	if source == destination || strings.HasPrefix(destination, source+"/") {
		return fmt.Errorf("%w: destination is inside source", ErrInvalidPath)
	}
	if err := w.ensureAbsent(destination); err != nil {
		return err
	}
	info, err := w.root.Lstat(rootPath(source))
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: symlinks are not copied", ErrInvalidPath)
	}
	return w.copyTree(source, destination, info)
}

func (w *Workspace) copyTree(source, destination string, info os.FileInfo) (err error) {
	if !info.IsDir() {
		return w.copyFile(source, destination, info)
	}
	if err := w.root.Mkdir(rootPath(destination), info.Mode().Perm()); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = w.root.RemoveAll(rootPath(destination))
		}
	}()
	file, err := w.root.Open(rootPath(source))
	if err != nil {
		return err
	}
	items, err := file.ReadDir(-1)
	_ = file.Close()
	if err != nil {
		return err
	}
	for _, item := range items {
		childSource := join(source, item.Name())
		childDestination := join(destination, item.Name())
		childInfo, err := w.root.Lstat(rootPath(childSource))
		if err != nil {
			return err
		}
		if childInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlinks are not copied", ErrInvalidPath)
		}
		if err := w.copyTree(childSource, childDestination, childInfo); err != nil {
			return err
		}
	}
	return nil
}

func (w *Workspace) copyFile(source, destination string, info os.FileInfo) error {
	input, err := w.root.Open(rootPath(source))
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := w.root.OpenFile(rootPath(destination), os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(output, input); err != nil {
		_ = output.Close()
		_ = w.root.Remove(rootPath(destination))
		return err
	}
	if err := output.Close(); err != nil {
		_ = w.root.Remove(rootPath(destination))
		return err
	}
	if err := w.root.Chmod(rootPath(destination), info.Mode().Perm()); err != nil {
		_ = w.root.Remove(rootPath(destination))
		return err
	}
	return nil
}

func details(rel string, info os.FileInfo) Details {
	name := ""
	if rel != "" {
		name = path.Base(rel)
	}
	return Details{
		Name:        name,
		Path:        rel,
		IsDir:       info.IsDir(),
		Size:        info.Size(),
		Modified:    info.ModTime(),
		Permissions: fmt.Sprintf("%03o", info.Mode().Perm()),
	}
}

// Write saves an editable text file, creating it when needed.
func (w *Workspace) Write(rel, content string) error {
	clean, err := cleanNonRoot(rel)
	if err != nil {
		return err
	}
	if len(content) > MaxEditSize {
		return ErrTooLarge
	}
	perm := os.FileMode(0o644)
	if info, err := w.root.Lstat(rootPath(clean)); err == nil {
		if info.IsDir() {
			return ErrIsDir
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlinks cannot be edited", ErrInvalidPath)
		}
		perm = info.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return err
	}
	temp := path.Join(path.Dir(clean), "."+path.Base(clean)+"."+hex.EncodeToString(suffix[:])+".tmp")
	file, err := w.root.OpenFile(rootPath(temp), os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if err := file.Chmod(perm); err != nil {
		_ = file.Close()
		_ = w.root.Remove(rootPath(temp))
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = w.root.Remove(rootPath(temp))
		}
	}()
	if _, err := file.Write([]byte(content)); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := w.root.Rename(rootPath(temp), rootPath(clean)); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// Create adds an empty file or a directory.
func (w *Workspace) Create(rel string, isDir bool) error {
	clean, err := cleanNonRoot(rel)
	if err != nil {
		return err
	}
	osPath := rootPath(clean)
	if err := w.ensureAbsent(clean); err != nil {
		return err
	}
	if isDir {
		return w.root.Mkdir(osPath, 0o755)
	}
	file, err := w.root.OpenFile(osPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	return file.Close()
}

// Delete removes a file or a directory tree.
func (w *Workspace) Delete(rel string) error {
	clean, err := cleanNonRoot(rel)
	if err != nil {
		return err
	}
	osPath := rootPath(clean)
	if _, err := w.root.Lstat(osPath); err != nil {
		return err
	}
	return w.root.RemoveAll(osPath)
}

// Rename moves or renames an entry inside the workspace.
func (w *Workspace) Rename(from, to string) error {
	source, destination, err := cleanPair(from, to)
	if err != nil {
		return err
	}
	if _, err := w.root.Lstat(rootPath(source)); err != nil {
		return err
	}
	if source == destination {
		return nil
	}
	if strings.HasPrefix(destination, source+"/") {
		return fmt.Errorf("%w: destination is inside source", ErrInvalidPath)
	}
	if err := w.ensureAbsent(destination); err != nil {
		return err
	}
	return w.root.Rename(rootPath(source), rootPath(destination))
}
