package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"acovia.net/terminax/internal/app"
	"acovia.net/terminax/internal/auth"
)

func newTestServer(t *testing.T) (*Server, *auth.Store) {
	t.Helper()
	dir := t.TempDir()
	store := auth.NewStore(dir)
	if err := store.SetPassword("admin", "correct horse"); err != nil {
		t.Fatal(err)
	}
	application, err := app.Open(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	return New(application), application.Auth
}

func perform(handler http.Handler, method, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	var reader *bytes.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	} else {
		reader = bytes.NewReader(nil)
	}
	request := httptest.NewRequest(method, path, reader)
	request.RemoteAddr = "192.0.2.1:1234"
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	for _, cookie := range cookies {
		if cookie != nil {
			request.AddCookie(cookie)
		}
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func sessionCookie(recorder *httptest.ResponseRecorder) *http.Cookie {
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == sessionCookieName {
			return cookie
		}
	}
	return nil
}

func TestAuthFlow(t *testing.T) {
	server, store := newTestServer(t)
	handler := server.Handler()

	if recorder := perform(handler, http.MethodGet, "/", nil); recorder.Code != http.StatusFound || recorder.Header().Get("Location") != "/login" {
		t.Fatalf("GET / = %d %q", recorder.Code, recorder.Header().Get("Location"))
	}
	loginPage := perform(handler, http.MethodGet, "/login", nil)
	if loginPage.Code != http.StatusOK || !strings.Contains(loginPage.Body.String(), `id="login-form"`) || !strings.Contains(loginPage.Body.String(), `id="login-password"`) {
		t.Fatalf("GET /login = %d", loginPage.Code)
	}
	if recorder := perform(handler, http.MethodGet, "/api/state", nil); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /api/state = %d", recorder.Code)
	}
	if recorder := perform(handler, http.MethodPost, "/api/login", map[string]string{"username": "admin", "password": "wrong password"}); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("wrong login = %d", recorder.Code)
	}

	login := perform(handler, http.MethodPost, "/api/login", map[string]string{"username": "admin", "password": "correct horse"}, nil)
	if login.Code != http.StatusOK {
		t.Fatalf("login = %d %s", login.Code, login.Body.String())
	}
	cookie := sessionCookie(login)
	if cookie == nil || cookie.Value == "" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie = %+v", cookie)
	}

	state := perform(handler, http.MethodGet, "/api/state", nil, cookie)
	if state.Code != http.StatusOK {
		t.Fatalf("authenticated /api/state = %d %s", state.Code, state.Body.String())
	}
	var payload struct {
		Username string `json:"username"`
	}
	if err := json.Unmarshal(state.Body.Bytes(), &payload); err != nil || payload.Username != "admin" {
		t.Fatalf("state = %s", state.Body.String())
	}
	if recorder := perform(handler, http.MethodGet, "/", nil, cookie); recorder.Code != http.StatusOK {
		t.Fatalf("authenticated GET / = %d", recorder.Code)
	}
	if recorder := perform(handler, http.MethodGet, "/login", nil, cookie); recorder.Code != http.StatusFound || recorder.Header().Get("Location") != "/" {
		t.Fatalf("authenticated GET /login = %d %q", recorder.Code, recorder.Header().Get("Location"))
	}

	logout := perform(handler, http.MethodPost, "/api/logout", nil, cookie)
	if logout.Code != http.StatusOK {
		t.Fatalf("logout = %d", logout.Code)
	}
	if cleared := sessionCookie(logout); cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("cleared cookie = %+v", cleared)
	}
	if recorder := perform(handler, http.MethodGet, "/api/state", nil, cookie); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("logged out session = %d", recorder.Code)
	}

	// Changing the password invalidates remaining sessions immediately.
	secondLogin := perform(handler, http.MethodPost, "/api/login", map[string]string{"username": "admin", "password": "correct horse"})
	secondCookie := sessionCookie(secondLogin)
	if secondCookie == nil {
		t.Fatal("second login did not set cookie")
	}
	if err := store.SetPassword("admin", "another password"); err != nil {
		t.Fatal(err)
	}
	if recorder := perform(handler, http.MethodGet, "/api/state", nil, secondCookie); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("session after password change = %d", recorder.Code)
	}
}

func TestCrossOriginPostRejected(t *testing.T) {
	server, _ := newTestServer(t)
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "correct horse"})
	request := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(body))
	request.RemoteAddr = "192.0.2.1:1234"
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://evil.example")
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("cross-origin login = %d %s", recorder.Code, recorder.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(body))
	request.RemoteAddr = "192.0.2.1:1234"
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://example.com")
	recorder = httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("same-origin login = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestSecureCookieBehindProxy(t *testing.T) {
	server, _ := newTestServer(t)
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "correct horse"})
	request := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(body))
	request.RemoteAddr = "192.0.2.1:1234"
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Forwarded-Proto", "https")
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	cookie := sessionCookie(recorder)
	if cookie == nil || !cookie.Secure {
		t.Fatalf("cookie = %+v", cookie)
	}
}

func TestAdminControl(t *testing.T) {
	server, _ := newTestServer(t)
	stopped := make(chan struct{})
	server.SetControl("secret-token", func() {
		select {
		case <-stopped:
		default:
			close(stopped)
		}
	})
	handler := server.Handler()

	if recorder := perform(handler, http.MethodPost, "/api/admin/reload", nil); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("reload without token = %d", recorder.Code)
	}
	reload := httptest.NewRequest(http.MethodPost, "/api/admin/reload", nil)
	reload.Header.Set("Authorization", "Bearer secret-token")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, reload)
	if recorder.Code != http.StatusOK {
		t.Fatalf("reload with token = %d %s", recorder.Code, recorder.Body.String())
	}

	stop := httptest.NewRequest(http.MethodPost, "/api/admin/stop", nil)
	stop.Header.Set("Authorization", "Bearer secret-token")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, stop)
	if recorder.Code != http.StatusOK {
		t.Fatalf("stop with token = %d", recorder.Code)
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("stop callback was not called")
	}
}
