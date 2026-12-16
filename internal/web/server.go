package web

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"acovia.net/terminax/internal/app"
	"acovia.net/terminax/internal/core"
)

//go:embed assets/*
var embedded embed.FS

const sseHeartbeatInterval = 20 * time.Second

type Server struct {
	App *app.App

	controlToken string
	stop         func()

	handler http.Handler
}

func New(application *app.App) *Server {
	server := &Server{App: application}
	server.handler = server.routes()
	return server
}

func (s *Server) Handler() http.Handler {
	return s.handler
}

// SetControl enables the local daemon control endpoints with a shared token.
func (s *Server) SetControl(token string, stop func()) {
	s.controlToken = token
	s.stop = stop
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	assetFS, err := fs.Sub(embedded, "assets")
	if err != nil {
		panic(err)
	}
	fileServer := http.FileServer(http.FS(assetFS))
	mux.Handle("GET /assets/", http.StripPrefix("/assets/", fileServer))
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/assets/terminax.svg", http.StatusFound)
	})
	mux.HandleFunc("GET /login", s.handleLoginPage)
	mux.HandleFunc("GET /", s.handleIndex)

	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/events", s.requireAuth(s.handleStateEvents))
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.handleLogout)
	mux.HandleFunc("GET /api/state", s.requireAuth(s.handleState))
	mux.HandleFunc("GET /api/instances", s.requireAuth(s.handleList))
	mux.HandleFunc("POST /api/instances", s.requireAuth(s.handleCreate))
	mux.HandleFunc("PUT /api/instances/{name}", s.requireAuth(s.handleUpdate))
	mux.HandleFunc("DELETE /api/instances/{name}", s.requireAuth(s.handleDelete))
	mux.HandleFunc("POST /api/instances/{name}/start", s.requireAuth(s.handleStart))
	mux.HandleFunc("POST /api/instances/{name}/stop", s.requireAuth(s.handleStop))
	mux.HandleFunc("POST /api/instances/{name}/input", s.requireAuth(s.handleInput))
	mux.HandleFunc("GET /api/instances/{name}/console", s.requireAuth(s.handleConsole))
	mux.HandleFunc("POST /api/instances/{name}/console/clear", s.requireAuth(s.handleConsoleClear))
	mux.HandleFunc("POST /api/instances/{name}/exec", s.requireAuth(s.handleExec))
	mux.HandleFunc("GET /api/instances/{name}/exec", s.requireAuth(s.handleExecPoll))
	mux.HandleFunc("GET /api/instances/{name}/exec/stream", s.requireAuth(s.handleExecStream))
	mux.HandleFunc("DELETE /api/instances/{name}/exec", s.requireAuth(s.handleExecStop))
	mux.HandleFunc("POST /api/instances/{name}/exec/clear", s.requireAuth(s.handleExecClear))
	mux.HandleFunc("POST /api/instances/{name}/exec/input", s.requireAuth(s.handleExecInput))
	mux.HandleFunc("GET /api/instances/{name}/files", s.requireAuth(s.handleFileList))
	mux.HandleFunc("POST /api/instances/{name}/files", s.requireAuth(s.handleFileCreate))
	mux.HandleFunc("DELETE /api/instances/{name}/files", s.requireAuth(s.handleFileDelete))
	mux.HandleFunc("POST /api/instances/{name}/files/rename", s.requireAuth(s.handleFileRename))
	mux.HandleFunc("GET /api/instances/{name}/file", s.requireAuth(s.handleFileRead))
	mux.HandleFunc("PUT /api/instances/{name}/file", s.requireAuth(s.handleFileWrite))
	mux.HandleFunc("GET /api/instances/{name}/files/details", s.requireAuth(s.handleFileDetails))
	mux.HandleFunc("GET /api/instances/{name}/files/download", s.requireAuth(s.handleFileDownload))
	mux.HandleFunc("POST /api/instances/{name}/files/copy", s.requireAuth(s.handleFileCopy))
	mux.HandleFunc("POST /api/instances/{name}/files/move", s.requireAuth(s.handleFileMove))
	mux.HandleFunc("PUT /api/instances/{name}/files/mode", s.requireAuth(s.handleFileMode))
	mux.HandleFunc("POST /api/admin/reload", s.handleControlReload)
	mux.HandleFunc("POST /api/admin/stop", s.handleControlStop)

	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "no-cache")
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			origin := r.Header.Get("Origin")
			if origin != "" {
				parsed, err := url.Parse(origin)
				if err != nil || !strings.EqualFold(parsed.Host, r.Host) {
					writeError(w, http.StatusForbidden, errors.New("cross-origin request rejected"))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if _, ok := s.currentSession(r); !ok {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	s.servePage(w, "index.html")
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.currentSession(r); ok {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	s.servePage(w, "login.html")
}

func (s *Server) servePage(w http.ResponseWriter, name string) {
	data, err := embedded.ReadFile("assets/" + name)
	if err != nil {
		http.Error(w, "web assets are missing", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handleControlReload(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeControl(w, r) {
		return
	}
	if err := s.App.Reload(); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeOK(w)
}

func (s *Server) handleControlStop(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeControl(w, r) {
		return
	}
	writeOK(w)
	if s.stop != nil {
		go s.stop()
	}
}

func (s *Server) authorizeControl(w http.ResponseWriter, r *http.Request) bool {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if s.controlToken == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.controlToken)) != 1 {
		writeError(w, http.StatusUnauthorized, errors.New("control token required"))
		return false
	}
	return true
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": s.App.Version})
}

func (s *Server) stateEvent(statuses []core.Status) map[string]any {
	return map[string]any{"instances": statuses, "exec_clears": s.App.Exec.Clears()}
}

func (s *Server) handleStateEvents(w http.ResponseWriter, r *http.Request) {
	statuses, changes, cancel := s.App.Manager.WatchState()
	defer cancel()
	stream, err := newEventStream(w)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if err := stream.send("state", s.stateEvent(statuses)); err != nil {
		return
	}
	heartbeat := time.NewTicker(sseHeartbeatInterval)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if _, ok := s.currentSession(r); !ok {
				return
			}
			if err := stream.ping(); err != nil {
				return
			}
		case <-changes:
			if err := stream.send("state", s.stateEvent(s.App.Manager.Statuses())); err != nil {
				return
			}
		}
	}
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	username, _ := sessionFrom(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"version":     s.App.Version,
		"data_dir":    s.App.Manager.DataDir(),
		"username":    username,
		"instances":   s.App.Manager.Statuses(),
		"exec_clears": s.App.Exec.Clears(),
	})
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"instances": s.App.Manager.Statuses()})
}

type instanceRequest struct {
	Name         string `json:"name"`
	StartCommand string `json:"start_command"`
	StopCommand  string `json:"stop_command"`
	WorkingDir   string `json:"working_dir"`
}

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	var request instanceRequest
	if !decodeBody(w, r, &request) {
		return
	}
	status, err := s.App.Manager.Create(core.Instance{
		Name:         request.Name,
		StartCommand: request.StartCommand,
		StopCommand:  request.StopCommand,
		WorkingDir:   request.WorkingDir,
	})
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"instance": status})
}

func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	var request instanceRequest
	if !decodeBody(w, r, &request) {
		return
	}
	name := r.PathValue("name")
	status, err := s.App.UpdateInstance(name, core.Instance{
		Name:         request.Name,
		StartCommand: request.StartCommand,
		StopCommand:  request.StopCommand,
		WorkingDir:   request.WorkingDir,
	})
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"instance": status})
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.App.DeleteInstance(name); err != nil {
		writeManagerError(w, err)
		return
	}
	writeOK(w)
}

func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	status, err := s.App.Manager.Start(r.PathValue("name"))
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"instance": status})
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	status, err := s.App.Manager.Stop(r.PathValue("name"))
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"instance": status})
}

type inputRequest struct {
	Text string `json:"text"`
}

func (s *Server) handleInput(w http.ResponseWriter, r *http.Request) {
	var request inputRequest
	if !decodeBody(w, r, &request) {
		return
	}
	if err := s.App.Manager.Send(r.PathValue("name"), request.Text); err != nil {
		writeManagerError(w, err)
		return
	}
	writeOK(w)
}

func (s *Server) handleConsole(w http.ResponseWriter, r *http.Request) {
	snapshot, events, cancel, err := s.App.Manager.Watch(r.PathValue("name"))
	if err != nil {
		writeManagerError(w, err)
		return
	}
	defer cancel()

	stream, err := newEventStream(w)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if err := stream.send("snapshot", snapshot); err != nil {
		return
	}
	heartbeat := time.NewTicker(sseHeartbeatInterval)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if _, ok := s.currentSession(r); !ok {
				return
			}
			if err := stream.ping(); err != nil {
				return
			}
		case event, ok := <-events:
			if !ok {
				return
			}
			var sendErr error
			switch event.Kind {
			case "line":
				sendErr = stream.send("line", event.Line)
			case "status":
				sendErr = stream.send("status", event.Status)
			case "clear":
				sendErr = stream.send("clear", map[string]any{})
			default:
				continue
			}
			if sendErr != nil {
				return
			}
		}
	}
}

func (s *Server) handleConsoleClear(w http.ResponseWriter, r *http.Request) {
	if err := s.App.Manager.ClearConsole(r.PathValue("name")); err != nil {
		writeManagerError(w, err)
		return
	}
	writeOK(w)
}

type eventStream struct {
	w       http.ResponseWriter
	flusher http.Flusher
}

func newEventStream(w http.ResponseWriter) (*eventStream, error) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, fmt.Errorf("streaming is not supported")
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	return &eventStream{w: w, flusher: flusher}, nil
}

func (s *eventStream) send(event string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, data); err != nil {
		return err
	}
	s.flusher.Flush()
	return nil
}

func (s *eventStream) ping() error {
	if _, err := io.WriteString(s.w, ": ping\n\n"); err != nil {
		return err
	}
	s.flusher.Flush()
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeOK(w http.ResponseWriter) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]any{"error": err.Error()})
}

func writeManagerError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, core.ErrNotFound):
		writeError(w, http.StatusNotFound, err)
	case errors.Is(err, core.ErrExists), errors.Is(err, core.ErrRunning), errors.Is(err, core.ErrStopped):
		writeError(w, http.StatusConflict, err)
	case errors.Is(err, core.ErrInvalid):
		writeError(w, http.StatusBadRequest, err)
	default:
		log.Printf("[ERROR] %v", err)
		writeError(w, http.StatusInternalServerError, err)
	}
}

func decodeBody(w http.ResponseWriter, r *http.Request, target any) bool {
	if err := decodeJSON(r, target); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

func decodeJSON(r *http.Request, target any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid request body: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return fmt.Errorf("invalid request body: unexpected trailing data")
	}
	return nil
}

// Serve runs the panel on listener until ctx is cancelled.
func (s *Server) Serve(ctx context.Context, listener net.Listener) error {
	server := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.Serve(listener)
	}()
	select {
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := server.Shutdown(shutdownCtx); err != nil {
		_ = server.Close()
	}
	cancel()
	err := <-serveErr
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
