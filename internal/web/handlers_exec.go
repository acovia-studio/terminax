package web

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"acovia.net/terminax/internal/app"
)

const (
	maxExecCommandLength = 4096
	maxExecInputLength   = 4096
	execWaitTimeout      = 20 * time.Second
	execAuthInterval     = 10 * time.Second
)

type execRequest struct {
	Command string `json:"command"`
}

func (s *Server) handleExec(w http.ResponseWriter, r *http.Request) {
	var request execRequest
	if !decodeBody(w, r, &request) {
		return
	}
	command := strings.TrimSpace(request.Command)
	if command == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("command is required"))
		return
	}
	if len(command) > maxExecCommandLength {
		writeError(w, http.StatusBadRequest, fmt.Errorf("command is too long"))
		return
	}
	snapshot, err := s.App.StartCommand(r.PathValue("name"), command)
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"job": snapshot})
}

func (s *Server) handleExecPoll(w http.ResponseWriter, r *http.Request) {
	after, _ := strconv.ParseUint(r.URL.Query().Get("after"), 10, 64)
	writeJSON(w, http.StatusOK, map[string]any{"job": s.App.Exec.Snapshot(r.PathValue("name"), after)})
}

func lastSeq(lines []app.ExecLine, after uint64) uint64 {
	for _, line := range lines {
		if line.Seq > after {
			after = line.Seq
		}
	}
	return after
}

func (s *Server) handleExecStream(w http.ResponseWriter, r *http.Request) {
	after, _ := strconv.ParseUint(r.URL.Query().Get("after"), 10, 64)
	name := r.PathValue("name")
	stream, err := newEventStream(w)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	snapshot := s.App.Exec.Snapshot(name, after)
	if snapshot == nil {
		_ = stream.send("idle", map[string]any{})
		return
	}
	if err := stream.send("snapshot", snapshot); err != nil {
		return
	}
	cleared := snapshot.Cleared
	revision := snapshot.Revision
	after = lastSeq(snapshot.Lines, after)
	if !snapshot.Running {
		return
	}
	lastAuth := time.Now()
	for {
		ctx, cancel := context.WithTimeout(r.Context(), execWaitTimeout)
		snapshot = s.App.Exec.Wait(name, after, cleared, revision, ctx)
		cancel()
		if snapshot == nil || r.Context().Err() != nil {
			return
		}
		if time.Since(lastAuth) >= execAuthInterval {
			if _, ok := s.currentSession(r); !ok {
				return
			}
			lastAuth = time.Now()
		}
		after = lastSeq(snapshot.Lines, after)
		changed := snapshot.Cleared != cleared || snapshot.Revision != revision
		cleared, revision = snapshot.Cleared, snapshot.Revision
		if changed || len(snapshot.Lines) > 0 {
			if err := stream.send("update", snapshot); err != nil {
				return
			}
		} else if err := stream.ping(); err != nil {
			return
		}
		if !snapshot.Running {
			return
		}
	}
}

func (s *Server) handleExecClear(w http.ResponseWriter, r *http.Request) {
	if err := s.App.ClearCommands(r.PathValue("name")); err != nil {
		writeManagerError(w, err)
		return
	}
	writeOK(w)
}

func (s *Server) handleExecInput(w http.ResponseWriter, r *http.Request) {
	var request inputRequest
	if !decodeBody(w, r, &request) {
		return
	}
	if len(request.Text) > maxExecInputLength {
		writeError(w, http.StatusBadRequest, fmt.Errorf("input is too long"))
		return
	}
	if err := s.App.InputCommand(r.PathValue("name"), request.Text); err != nil {
		writeManagerError(w, err)
		return
	}
	writeOK(w)
}

func (s *Server) handleExecStop(w http.ResponseWriter, r *http.Request) {
	if err := s.App.StopCommand(r.PathValue("name")); err != nil {
		writeManagerError(w, err)
		return
	}
	writeOK(w)
}
