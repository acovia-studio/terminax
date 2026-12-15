package web

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"acovia.net/terminax/internal/app"
)

const sessionCookieName = "terminax_session"

type sessionContextKey struct{}

func sessionFrom(r *http.Request) (string, bool) {
	username, ok := r.Context().Value(sessionContextKey{}).(string)
	return username, ok
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func sessionToken(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (s *Server) currentSession(r *http.Request) (string, bool) {
	token := sessionToken(r)
	if token == "" {
		return "", false
	}
	return s.App.Sessions.Current(token)
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := sessionToken(r)
		if token == "" {
			writeError(w, http.StatusUnauthorized, errors.New("authentication required"))
			return
		}
		username, ok := s.App.Sessions.Current(token)
		if !ok {
			writeError(w, http.StatusUnauthorized, errors.New("authentication required"))
			return
		}
		if s.App.Sessions.Renew(token) {
			writeSessionCookie(w, r, token, time.Now().Add(app.SessionLifetime), int(app.SessionLifetime.Seconds()))
		}
		ctx := context.WithValue(r.Context(), sessionContextKey{}, username)
		next(w, r.WithContext(ctx))
	}
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !s.App.Sessions.Attempt(ip) {
		w.Header().Set("Retry-After", strconv.Itoa(int(app.LoginFailureWindow.Seconds())))
		writeError(w, http.StatusTooManyRequests, errors.New("too many login attempts"))
		return
	}
	var request loginRequest
	if !decodeBody(w, r, &request) {
		return
	}
	user, ok, err := s.App.Auth.Authenticate(request.Username, request.Password)
	if err != nil {
		log.Printf("[ERROR] load credentials: %v", err)
		writeError(w, http.StatusInternalServerError, errors.New("authentication is not configured"))
		return
	}
	if !ok {
		writeError(w, http.StatusUnauthorized, errors.New("invalid username or password"))
		return
	}
	s.App.Sessions.ClearFailures(ip)
	username := strings.TrimSpace(request.Username)
	token, err := s.App.Sessions.Create(username, user)
	if err != nil {
		log.Printf("[ERROR] create session: %v", err)
		writeError(w, http.StatusInternalServerError, errors.New("could not create session"))
		return
	}
	writeSessionCookie(w, r, token, time.Now().Add(app.SessionLifetime), int(app.SessionLifetime.Seconds()))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "username": username})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if token := sessionToken(r); token != "" {
		s.App.Sessions.Destroy(token)
	}
	writeSessionCookie(w, r, "", time.Unix(1, 0), -1)
	writeOK(w)
}

func writeSessionCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   requestIsHTTPS(r),
		Expires:  expires,
		MaxAge:   maxAge,
	})
}

func requestIsHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}
