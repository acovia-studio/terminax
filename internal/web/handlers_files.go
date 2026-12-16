package web

import (
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"strconv"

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
		errors.Is(err, files.ErrIsDir), errors.Is(err, files.ErrNotDir):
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
		writeError(w, http.StatusForbidden, err)
	default:
		log.Printf("[ERROR] %v", err)
		writeError(w, http.StatusInternalServerError, err)
	}
}

func parseURLPath(w http.ResponseWriter, value string) (string, bool) {
	path, err := files.ParseURLPath(value)
	if err != nil {
		writeFilesError(w, err)
		return "", false
	}
	return path, true
}

func queryURLPath(w http.ResponseWriter, r *http.Request) (string, bool) {
	value := r.URL.Query().Get("path")
	if value == "" {
		value = "/"
	}
	return parseURLPath(w, value)
}

func (s *Server) handleFileList(w http.ResponseWriter, r *http.Request) {
	path, ok := queryURLPath(w, r)
	if !ok {
		return
	}
	s.withWorkspace(w, r, func(workspace *files.Workspace, directory string) {
		clean, entries, err := workspace.List(path)
		if err != nil {
			writeFilesError(w, err)
			return
		}
		for i := range entries {
			entries[i].Path = files.URLPath(entries[i].Path)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"directory": directory,
			"path":      files.URLPath(clean),
			"entries":   entries,
		})
	})
}

func (s *Server) handleFileRead(w http.ResponseWriter, r *http.Request) {
	path, ok := queryURLPath(w, r)
	if !ok {
		return
	}
	s.withWorkspace(w, r, func(workspace *files.Workspace, _ string) {
		file, err := workspace.Read(path)
		if err != nil {
			writeFilesError(w, err)
			return
		}
		file.Path = files.URLPath(file.Path)
		writeJSON(w, http.StatusOK, map[string]any{"file": file})
	})
}

func (s *Server) handleFileWrite(w http.ResponseWriter, r *http.Request) {
	path, ok := queryURLPath(w, r)
	if !ok {
		return
	}
	s.withWorkspace(w, r, func(workspace *files.Workspace, _ string) {
		data, err := io.ReadAll(io.LimitReader(r.Body, files.MaxEditSize+1))
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if len(data) > files.MaxEditSize {
			writeFilesError(w, files.ErrTooLarge)
			return
		}
		if err := workspace.Write(path, string(data)); err != nil {
			writeFilesError(w, err)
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
	path, ok := parseURLPath(w, request.Path)
	if !ok {
		return
	}
	s.withWorkspace(w, r, func(workspace *files.Workspace, _ string) {
		if err := workspace.Create(path, request.Kind == "dir"); err != nil {
			writeFilesError(w, err)
			return
		}
		writeOK(w)
	})
}

func (s *Server) handleFileDelete(w http.ResponseWriter, r *http.Request) {
	path, ok := queryURLPath(w, r)
	if !ok {
		return
	}
	s.withWorkspace(w, r, func(workspace *files.Workspace, _ string) {
		if err := workspace.Delete(path); err != nil {
			writeFilesError(w, err)
			return
		}
		writeOK(w)
	})
}

type fileRenameRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func (s *Server) handleFileRename(w http.ResponseWriter, r *http.Request) {
	var request fileRenameRequest
	if !decodeBody(w, r, &request) {
		return
	}
	from, ok := parseURLPath(w, request.From)
	if !ok {
		return
	}
	to, ok := parseURLPath(w, request.To)
	if !ok {
		return
	}
	s.withWorkspace(w, r, func(workspace *files.Workspace, _ string) {
		if err := workspace.Rename(from, to); err != nil {
			writeFilesError(w, err)
			return
		}
		writeOK(w)
	})
}

func (s *Server) handleFileDetails(w http.ResponseWriter, r *http.Request) {
	path, ok := queryURLPath(w, r)
	if !ok {
		return
	}
	s.withWorkspace(w, r, func(workspace *files.Workspace, _ string) {
		details, err := workspace.Stat(path)
		if err != nil {
			writeFilesError(w, err)
			return
		}
		details.Path = files.URLPath(details.Path)
		writeJSON(w, http.StatusOK, map[string]any{"file": details})
	})
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	path, ok := queryURLPath(w, r)
	if !ok {
		return
	}
	s.withWorkspace(w, r, func(workspace *files.Workspace, _ string) {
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

type fileTransferRequest struct {
	Path  string   `json:"path"`
	Names []string `json:"names"`
	To    string   `json:"to"`
}

func (s *Server) handleFileCopy(w http.ResponseWriter, r *http.Request) {
	s.handleFileTransfer(w, r, false)
}

func (s *Server) handleFileMove(w http.ResponseWriter, r *http.Request) {
	s.handleFileTransfer(w, r, true)
}

func (s *Server) handleFileTransfer(w http.ResponseWriter, r *http.Request, move bool) {
	var request fileTransferRequest
	if !decodeBody(w, r, &request) {
		return
	}
	source, ok := parseURLPath(w, request.Path)
	if !ok {
		return
	}
	destination, ok := parseURLPath(w, request.To)
	if !ok {
		return
	}
	s.withWorkspace(w, r, func(workspace *files.Workspace, _ string) {
		var err error
		if move {
			err = workspace.MoveMany(source, request.Names, destination)
		} else {
			err = workspace.CopyMany(source, request.Names, destination)
		}
		if err != nil {
			writeFilesError(w, err)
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
	path, ok := parseURLPath(w, request.Path)
	if !ok {
		return
	}
	s.withWorkspace(w, r, func(workspace *files.Workspace, _ string) {
		if err := workspace.Chmod(path, os.FileMode(parsed)); err != nil {
			writeFilesError(w, err)
			return
		}
		writeOK(w)
	})
}
