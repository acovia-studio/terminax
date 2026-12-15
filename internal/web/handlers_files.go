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
	"strconv"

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

// isConfigFile reports whether rel names one of the server configuration files
// inside the data directory.
func (s *Server) isConfigFile(directory, rel string) bool {
	clean, err := files.Clean(rel)
	if err != nil || (clean != auth.FileName && clean != core.InstancesFileName) {
		return false
	}
	dirInfo, err := os.Stat(directory)
	if err != nil {
		return false
	}
	dataInfo, err := os.Stat(s.App.DataDir)
	if err != nil {
		return false
	}
	return os.SameFile(dirInfo, dataInfo)
}

// reloadConfig applies a file API change that touched auth.json or
// instances.json. When the new configuration is rejected, revert restores the
// previous file so the disk and the running server stay in sync.
func (s *Server) reloadConfig(directory, rel string, revert func()) error {
	if !s.isConfigFile(directory, rel) {
		return nil
	}
	if err := s.App.Reload(); err != nil {
		if revert != nil {
			revert()
		}
		return fmt.Errorf("configuration was not applied, change reverted: %w", err)
	}
	return nil
}

func readConfigFile(directory, rel string) ([]byte, os.FileMode, bool) {
	clean, err := files.Clean(rel)
	if err != nil || clean == "" {
		return nil, 0, false
	}
	full := filepath.Join(directory, filepath.FromSlash(clean))
	info, err := os.Stat(full)
	if err != nil {
		return nil, 0, false
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, 0, false
	}
	return data, info.Mode().Perm(), true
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
		var previous []byte
		var previousMode os.FileMode
		hadPrevious := false
		if s.isConfigFile(directory, path) {
			previous, previousMode, hadPrevious = readConfigFile(directory, path)
		}
		if err := workspace.Write(path, string(data)); err != nil {
			writeFilesError(w, err)
			return
		}
		err = s.reloadConfig(directory, path, func() {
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
		if err := workspace.Create(request.Path, request.Kind == "dir"); err != nil {
			writeFilesError(w, err)
			return
		}
		err := s.reloadConfig(directory, request.Path, func() {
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
		var previous []byte
		var previousMode os.FileMode
		hadPrevious := false
		if s.isConfigFile(directory, path) {
			previous, previousMode, hadPrevious = readConfigFile(directory, path)
		}
		if err := workspace.Delete(path); err != nil {
			writeFilesError(w, err)
			return
		}
		err := s.reloadConfig(directory, path, func() {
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
		if err := workspace.Rename(request.From, request.To); err != nil {
			writeFilesError(w, err)
			return
		}
		touched := request.To
		if s.isConfigFile(directory, request.From) {
			touched = request.From
		}
		err := s.reloadConfig(directory, touched, func() {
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
		if err := workspace.Copy(request.From, request.To); err != nil {
			writeFilesError(w, err)
			return
		}
		err := s.reloadConfig(directory, request.To, func() {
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
