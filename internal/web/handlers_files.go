package web

import (
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"acovia.net/terminax/internal/auth"
	"acovia.net/terminax/internal/core"
	"acovia.net/terminax/internal/files"
)

func (s *Server) openWorkspace(w http.ResponseWriter, r *http.Request) (*files.Workspace, string, bool) {
	directory, _, err := s.App.InstanceDirectory(r.PathValue("name"))
	if err != nil {
		writeManagerError(w, err)
		return nil, "", false
	}
	workspace, err := files.Open(directory)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("open working directory %s: %w", directory, err))
		return nil, "", false
	}
	return workspace, directory, true
}

func (s *Server) withWorkspace(w http.ResponseWriter, r *http.Request, action func(*files.Workspace, string)) {
	workspace, directory, ok := s.openWorkspace(w, r)
	if !ok {
		return
	}
	defer workspace.Close()
	action(workspace, directory)
}

func writeFilesError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, files.ErrInvalidPath), errors.Is(err, files.ErrRoot),
		errors.Is(err, files.ErrIsDir):
		writeError(w, http.StatusBadRequest, err)
	case errors.Is(err, files.ErrBinary):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "code": "binary"})
	case errors.Is(err, files.ErrTooLarge):
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": err.Error(), "code": "too_large"})
	case errors.Is(err, os.ErrNotExist):
		writeError(w, http.StatusNotFound, err)
	case errors.Is(err, os.ErrExist):
		writeError(w, http.StatusConflict, err)
	case errors.Is(err, os.ErrInvalid):
		writeError(w, http.StatusBadRequest, err)
	case errors.Is(err, os.ErrPermission):
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": "permission denied: the file is read-only or locked",
			"code":  "permission",
		})
	default:
		log.Printf("[ERROR] %v", err)
		writeError(w, http.StatusInternalServerError, err)
	}
}

var configFileNames = []string{auth.FileName, core.InstancesFileName}

// caseInsensitiveNames reports whether the platform treats names that differ
// only in case as the same file.
const caseInsensitiveNames = runtime.GOOS == "windows" || runtime.GOOS == "darwin"

// isConfigFile reports whether rel names one of the server configuration files
// inside the data directory. Existing regular files are compared by identity so
// case variants on case-insensitive filesystems are recognised; symlinks and
// directories are left to the workspace policy. A missing file is matched by
// name, which covers creating a configuration file.
func (s *Server) isConfigFile(directory, rel string) bool {
	clean, err := files.Clean(rel)
	if err != nil || clean == "" || strings.Contains(clean, "/") {
		return false
	}
	dirInfo, err := os.Stat(directory)
	if err != nil {
		return false
	}
	dataInfo, err := os.Stat(s.App.DataDir)
	if err != nil || !os.SameFile(dirInfo, dataInfo) {
		return false
	}
	target := filepath.Join(directory, filepath.FromSlash(clean))
	if info, err := os.Lstat(target); err == nil {
		if !info.Mode().IsRegular() {
			return false
		}
		for _, name := range configFileNames {
			configInfo, err := os.Stat(filepath.Join(s.App.DataDir, name))
			if err == nil && os.SameFile(info, configInfo) {
				return true
			}
		}
		return false
	}
	for _, name := range configFileNames {
		if clean == name || (caseInsensitiveNames && strings.EqualFold(clean, name)) {
			return true
		}
	}
	return false
}

// applyConfigChange reloads the server after a Files API operation that
// touched a configuration file. isConfig must be computed before the operation
// so a renamed or deleted file is still recognised. When the configuration is
// rejected, or when the operation removed the file, revert restores the
// previous state so the disk and the running server stay in sync.
func (s *Server) applyConfigChange(directory, rel string, isConfig bool, revert func()) error {
	if !isConfig {
		return nil
	}
	clean, err := files.Clean(rel)
	if err != nil {
		return nil
	}
	if _, err := os.Stat(filepath.Join(directory, filepath.FromSlash(clean))); errors.Is(err, os.ErrNotExist) {
		if revert != nil {
			revert()
		}
		return fmt.Errorf("configuration file %s cannot be deleted or renamed", clean)
	}
	if err := s.App.Reload(); err != nil {
		if revert != nil {
			revert()
		}
		return fmt.Errorf("configuration was not applied, change reverted: %w", err)
	}
	return nil
}

// readConfigFile snapshots a configuration file before it is changed. A
// missing file returns exists=false and no error; any other failure is
// returned so the caller can abort before touching the file.
func readConfigFile(directory, rel string) ([]byte, os.FileMode, bool, error) {
	clean, err := files.Clean(rel)
	if err != nil || clean == "" {
		return nil, 0, false, nil
	}
	full := filepath.Join(directory, filepath.FromSlash(clean))
	info, err := os.Stat(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, false, nil
		}
		return nil, 0, false, err
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, 0, false, err
	}
	return data, info.Mode().Perm(), true, nil
}

func (s *Server) handleFileList(w http.ResponseWriter, r *http.Request) {
	s.withWorkspace(w, r, func(workspace *files.Workspace, directory string) {
		clean, entries, err := workspace.List(r.URL.Query().Get("path"))
		if err != nil {
			writeFilesError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"directory": directory,
			"path":      clean,
			"entries":   entries,
		})
	})
}

func (s *Server) handleFileRead(w http.ResponseWriter, r *http.Request) {
	s.withWorkspace(w, r, func(workspace *files.Workspace, _ string) {
		file, err := workspace.Read(r.URL.Query().Get("path"))
		if err != nil {
			writeFilesError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"file": file})
	})
}

func (s *Server) handleFileWrite(w http.ResponseWriter, r *http.Request) {
	s.withWorkspace(w, r, func(workspace *files.Workspace, directory string) {
		data, err := io.ReadAll(io.LimitReader(r.Body, files.MaxEditSize+1))
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if len(data) > files.MaxEditSize {
			writeFilesError(w, files.ErrTooLarge)
			return
		}
		path := r.URL.Query().Get("path")
		isConfig := s.isConfigFile(directory, path)
		var previous []byte
		var previousMode os.FileMode
		hadPrevious := false
		if isConfig {
			var readErr error
			previous, previousMode, hadPrevious, readErr = readConfigFile(directory, path)
			if readErr != nil {
				writeFilesError(w, readErr)
				return
			}
		}
		if err := workspace.Write(path, string(data)); err != nil {
			writeFilesError(w, err)
			return
		}
		err = s.applyConfigChange(directory, path, isConfig, func() {
			if hadPrevious {
				if writeErr := workspace.Write(path, string(previous)); writeErr == nil {
					_ = workspace.Chmod(path, previousMode)
				}
			} else {
				_ = workspace.Delete(path)
			}
		})
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeOK(w)
	})
}

type fileCreateRequest struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

func (s *Server) handleFileCreate(w http.ResponseWriter, r *http.Request) {
	var request fileCreateRequest
	if !decodeBody(w, r, &request) {
		return
	}
	if request.Kind != "file" && request.Kind != "dir" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("kind must be file or dir"))
		return
	}
	s.withWorkspace(w, r, func(workspace *files.Workspace, directory string) {
		isConfig := s.isConfigFile(directory, request.Path)
		if err := workspace.Create(request.Path, request.Kind == "dir"); err != nil {
			writeFilesError(w, err)
			return
		}
		err := s.applyConfigChange(directory, request.Path, isConfig, func() {
			_ = workspace.Delete(request.Path)
		})
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeOK(w)
	})
}

func (s *Server) handleFileDelete(w http.ResponseWriter, r *http.Request) {
	s.withWorkspace(w, r, func(workspace *files.Workspace, directory string) {
		path := r.URL.Query().Get("path")
		isConfig := s.isConfigFile(directory, path)
		var previous []byte
		var previousMode os.FileMode
		hadPrevious := false
		if isConfig {
			var readErr error
			previous, previousMode, hadPrevious, readErr = readConfigFile(directory, path)
			if readErr != nil {
				writeFilesError(w, readErr)
				return
			}
		}
		if err := workspace.Delete(path); err != nil {
			writeFilesError(w, err)
			return
		}
		err := s.applyConfigChange(directory, path, isConfig, func() {
			if hadPrevious {
				if writeErr := workspace.Write(path, string(previous)); writeErr == nil {
					_ = workspace.Chmod(path, previousMode)
				}
			}
		})
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeOK(w)
	})
}

func (s *Server) handleFileRename(w http.ResponseWriter, r *http.Request) {
	var request filePairRequest
	if !decodeBody(w, r, &request) {
		return
	}
	s.withWorkspace(w, r, func(workspace *files.Workspace, directory string) {
		touched := ""
		if s.isConfigFile(directory, request.From) {
			touched = request.From
		} else if s.isConfigFile(directory, request.To) {
			touched = request.To
		}
		if err := workspace.Rename(request.From, request.To); err != nil {
			writeFilesError(w, err)
			return
		}
		isConfig := touched != ""
		err := s.applyConfigChange(directory, touched, isConfig, func() {
			_ = workspace.Rename(request.To, request.From)
		})
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeOK(w)
	})
}

func (s *Server) handleFileDetails(w http.ResponseWriter, r *http.Request) {
	s.withWorkspace(w, r, func(workspace *files.Workspace, _ string) {
		file, err := workspace.Stat(r.URL.Query().Get("path"))
		if err != nil {
			writeFilesError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"file": file})
	})
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	s.withWorkspace(w, r, func(workspace *files.Workspace, _ string) {
		path := r.URL.Query().Get("path")
		details, err := workspace.Stat(path)
		if err != nil {
			writeFilesError(w, err)
			return
		}
		if details.IsDir {
			name := details.Name
			if name == "" {
				name = r.PathValue("name")
			}
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name + ".zip"}))
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Cache-Control", "no-store")
			if err := workspace.Zip(path, w); err != nil {
				log.Printf("[ERROR] zip %s: %v", details.Path, err)
				panic(http.ErrAbortHandler)
			}
			return
		}
		file, info, err := workspace.OpenRead(path)
		if err != nil {
			writeFilesError(w, err)
			return
		}
		defer file.Close()
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": info.Name}))
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, info.Name, info.Modified, file)
	})
}

type filePairRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func (s *Server) handleFileCopy(w http.ResponseWriter, r *http.Request) {
	var request filePairRequest
	if !decodeBody(w, r, &request) {
		return
	}
	s.withWorkspace(w, r, func(workspace *files.Workspace, directory string) {
		isConfig := s.isConfigFile(directory, request.To)
		if err := workspace.Copy(request.From, request.To); err != nil {
			writeFilesError(w, err)
			return
		}
		err := s.applyConfigChange(directory, request.To, isConfig, func() {
			_ = workspace.Delete(request.To)
		})
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeOK(w)
	})
}

type fileModeRequest struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
}

func (s *Server) handleFileMode(w http.ResponseWriter, r *http.Request) {
	var request fileModeRequest
	if !decodeBody(w, r, &request) {
		return
	}
	parsed, err := strconv.ParseUint(request.Mode, 8, 32)
	if err != nil || parsed > 0o777 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("mode must be an octal value between 000 and 777"))
		return
	}
	s.withWorkspace(w, r, func(workspace *files.Workspace, _ string) {
		if err := workspace.Chmod(request.Path, os.FileMode(parsed)); err != nil {
			writeFilesError(w, err)
			return
		}
		writeOK(w)
	})
}
