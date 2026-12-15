// Package auth stores and verifies panel user accounts.
package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"acovia.net/terminax/internal/atomicfile"
)

const (
	// FileName is the credential file inside the data directory.
	FileName = "auth.json"

	// DefaultIterations is the PBKDF2-HMAC-SHA256 cost for new passwords.
	DefaultIterations = 600000

	// MinPasswordLength is the minimum number of characters in a password.
	MinPasswordLength = 8
	// MaxPasswordLength caps login input so hashing stays cheap.
	MaxPasswordLength = 1024
	// MaxUsernameLength is the maximum number of characters in a username.
	MaxUsernameLength = 64

	maxIterations = 10000000
	saltSize      = 16
	keySize       = 32
)

var (
	// ErrNotConfigured means auth.json does not exist or has no users.
	ErrNotConfigured = errors.New("no account configured")
	// ErrInvalidUsername means the username is empty, too long or has control characters.
	ErrInvalidUsername = errors.New("invalid username")
	// ErrInvalidPassword means the password is too short or too long.
	ErrInvalidPassword = errors.New("invalid password")
)

// User is one panel account. Only a salted PBKDF2 hash is stored; the
// password itself is never written to disk.
type User struct {
	PasswordHash string `json:"password_hash"`
	Salt         string `json:"salt"`
	Iterations   int    `json:"iterations"`
}

// Store reads and writes auth.json in a data directory. The file maps each
// username to its User configuration.
type Store struct {
	dir        string
	iterations int
	mu         sync.Mutex
	loaded     bool
	users      map[string]User
}

// NewStore returns a store rooted at dir.
func NewStore(dir string) *Store {
	return &Store{dir: dir, iterations: DefaultIterations}
}

// SetPassword creates or updates one user while keeping other accounts.
func (s *Store) SetPassword(username, password string) error {
	username = strings.TrimSpace(username)
	if err := validateUsername(username); err != nil {
		return err
	}
	if utf8.RuneCountInString(password) < MinPasswordLength {
		return fmt.Errorf("%w: must be at least %d characters", ErrInvalidPassword, MinPasswordLength)
	}
	if len(password) > MaxPasswordLength {
		return fmt.Errorf("%w: must be at most %d bytes", ErrInvalidPassword, MaxPasswordLength)
	}
	salt := make([]byte, saltSize)
	if _, err := rand.Read(salt); err != nil {
		return fmt.Errorf("generate salt: %w", err)
	}
	hash, err := pbkdf2.Key(sha256.New, password, salt, s.iterations, keySize)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	users, err := s.readUsersDisk()
	if err != nil && !errors.Is(err, ErrNotConfigured) {
		return err
	}
	if users == nil {
		users = make(map[string]User)
	}
	users[username] = User{
		PasswordHash: base64.RawStdEncoding.EncodeToString(hash),
		Salt:         base64.RawStdEncoding.EncodeToString(salt),
		Iterations:   s.iterations,
	}
	return s.saveLocked(users)
}

// DeleteUser removes one user while keeping all others.
func (s *Store) DeleteUser(username string) error {
	username = strings.TrimSpace(username)
	if err := validateUsername(username); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	users, err := s.readUsersDisk()
	if err != nil {
		if errors.Is(err, ErrNotConfigured) {
			return fmt.Errorf("no such user: %s", username)
		}
		return err
	}
	if _, ok := users[username]; !ok {
		return fmt.Errorf("no such user: %s", username)
	}
	delete(users, username)
	return s.saveLocked(users)
}

func (s *Store) saveLocked(users map[string]User) error {
	data, err := json.MarshalIndent(users, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	if err := atomicfile.Write(filepath.Join(s.dir, FileName), data, 0o600); err != nil {
		return err
	}
	s.users = users
	s.loaded = true
	return nil
}

// Load returns the cached users, reading disk on first use.
func (s *Store) Load() (map[string]User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loaded {
		if len(s.users) == 0 {
			return nil, ErrNotConfigured
		}
		return s.users, nil
	}
	return s.loadLocked()
}

// PrepareReload reads auth.json without changing the cached users.
func (s *Store) PrepareReload() (map[string]User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readUsersDisk()
}

// ApplyReload replaces the cached users with a previously prepared snapshot.
func (s *Store) ApplyReload(users map[string]User) {
	s.mu.Lock()
	s.users = users
	s.loaded = true
	s.mu.Unlock()
}

// Reload re-reads auth.json from disk, replacing the cached users on success.
// A malformed file leaves the previous cache intact.
func (s *Store) Reload() (map[string]User, error) {
	users, err := s.PrepareReload()
	if err != nil {
		if errors.Is(err, ErrNotConfigured) {
			s.ApplyReload(nil)
		}
		return nil, err
	}
	s.ApplyReload(users)
	return users, nil
}

func (s *Store) loadLocked() (map[string]User, error) {
	users, err := s.readUsersDisk()
	if err != nil {
		if errors.Is(err, ErrNotConfigured) {
			s.loaded = true
			s.users = nil
		}
		return nil, err
	}
	s.users = users
	s.loaded = true
	return users, nil
}

// Users returns sorted usernames. A missing auth.json has no users.
func (s *Store) Users() ([]string, error) {
	users, err := s.Load()
	if errors.Is(err, ErrNotConfigured) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(users))
	for name := range users {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// Authenticate checks a username and password. The derivation runs even when
// the username is unknown so both failures take the same time.
func (s *Store) Authenticate(username, password string) (User, bool, error) {
	users, err := s.Load()
	if errors.Is(err, ErrNotConfigured) {
		return User{}, false, nil
	}
	if err != nil {
		return User{}, false, err
	}
	username = strings.TrimSpace(username)
	user, ok := users[username]
	if !ok {
		dummy := User{
			PasswordHash: base64.RawStdEncoding.EncodeToString(make([]byte, keySize)),
			Salt:         base64.RawStdEncoding.EncodeToString(make([]byte, saltSize)),
			Iterations:   s.iterations,
		}
		_ = dummy.verify(password)
		return User{}, false, nil
	}
	return user, user.verify(password), nil
}

func (s *Store) readUsersDisk() (map[string]User, error) {
	data, err := os.ReadFile(filepath.Join(s.dir, FileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotConfigured
		}
		return nil, fmt.Errorf("read %s: %w", FileName, err)
	}
	var users map[string]User
	if err := json.Unmarshal(data, &users); err != nil {
		return nil, fmt.Errorf("parse %s: %w", FileName, err)
	}
	if len(users) == 0 {
		return nil, ErrNotConfigured
	}
	for username, user := range users {
		if err := validateUsername(username); err != nil {
			return nil, fmt.Errorf("invalid %s user %q: %w", FileName, username, err)
		}
		if username != strings.TrimSpace(username) {
			return nil, fmt.Errorf("invalid %s: username %q has surrounding whitespace", FileName, username)
		}
		if err := user.validate(); err != nil {
			return nil, fmt.Errorf("invalid %s user %q: %w", FileName, username, err)
		}
	}
	return users, nil
}

func (u User) verify(password string) bool {
	if len(password) > MaxPasswordLength {
		return false
	}
	hash, salt, err := u.credentials()
	if err != nil {
		return false
	}
	derived, err := pbkdf2.Key(sha256.New, password, salt, u.Iterations, len(hash))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(derived, hash) == 1
}

// Fingerprint identifies a user's current credentials so a password change can
// invalidate that user's sessions.
func (u User) Fingerprint() string {
	digest := sha256.Sum256([]byte(u.PasswordHash + "\x00" + u.Salt + "\x00" + strconv.Itoa(u.Iterations)))
	return hex.EncodeToString(digest[:])
}

func (u User) validate() error {
	_, _, err := u.credentials()
	return err
}

func (u User) credentials() ([]byte, []byte, error) {
	hash, err := base64.RawStdEncoding.DecodeString(u.PasswordHash)
	if err != nil || len(hash) != keySize {
		return nil, nil, errors.New("password_hash is not a valid hash")
	}
	salt, err := base64.RawStdEncoding.DecodeString(u.Salt)
	if err != nil || len(salt) != saltSize {
		return nil, nil, errors.New("salt is not valid")
	}
	if u.Iterations < 1 || u.Iterations > maxIterations {
		return nil, nil, fmt.Errorf("iterations must be between 1 and %d", maxIterations)
	}
	return hash, salt, nil
}

func validateUsername(username string) error {
	if username == "" {
		return fmt.Errorf("%w: must not be empty", ErrInvalidUsername)
	}
	if utf8.RuneCountInString(username) > MaxUsernameLength {
		return fmt.Errorf("%w: must be at most %d characters", ErrInvalidUsername, MaxUsernameLength)
	}
	for _, char := range username {
		if unicode.IsControl(char) {
			return fmt.Errorf("%w: control characters are not allowed", ErrInvalidUsername)
		}
	}
	return nil
}
