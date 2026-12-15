package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"acovia.net/terminax/internal/atomicfile"
	"acovia.net/terminax/internal/auth"
)

const (
	pidFileName = "terminax.pid"
	logFileName = "terminax.log"
)

var errNotRunning = errors.New("terminax is not running")

type daemonState struct {
	PID   int    `json:"pid"`
	Addr  string `json:"addr"`
	Port  int    `json:"port"`
	Token string `json:"token"`
}

func daemonStatePath(dataDir string) string {
	return filepath.Join(dataDir, pidFileName)
}

func loadDaemonState(dataDir string) (daemonState, error) {
	data, err := os.ReadFile(daemonStatePath(dataDir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return daemonState{}, errNotRunning
		}
		return daemonState{}, fmt.Errorf("read %s: %w", pidFileName, err)
	}
	var state daemonState
	if err := json.Unmarshal(data, &state); err != nil {
		return daemonState{}, fmt.Errorf("parse %s: %w", pidFileName, err)
	}
	if state.PID <= 0 || state.Port <= 0 || state.Token == "" {
		return daemonState{}, fmt.Errorf("invalid %s", pidFileName)
	}
	return state, nil
}

func writeDaemonState(dataDir string, state daemonState) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return atomicfile.Write(daemonStatePath(dataDir), data, 0o600)
}

func removeDaemonState(dataDir string, state daemonState) {
	current, err := loadDaemonState(dataDir)
	if err != nil {
		return
	}
	if current.PID == state.PID && current.Token == state.Token {
		_ = os.Remove(daemonStatePath(dataDir))
	}
}

func (s daemonState) controlURL(action string) string {
	return strings.TrimSuffix(panelURL(s.Addr, s.Port), "/") + "/api/admin/" + action
}

func runDaemon(address string, port int, dataDir string) error {
	if state, err := loadDaemonState(dataDir); err == nil {
		if processAlive(state.PID) {
			return fmt.Errorf("terminax is already running (pid %d)", state.PID)
		}
		_ = os.Remove(daemonStatePath(dataDir))
	} else if !errors.Is(err, errNotRunning) {
		return err
	}

	store := auth.NewStore(dataDir)
	if _, err := store.Load(); err != nil {
		if errors.Is(err, auth.ErrNotConfigured) {
			return fmt.Errorf("no login configured in %s: run `terminax passwd <username> --data-dir %s` first", dataDir, dataDir)
		}
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	logPath := filepath.Join(dataDir, logFileName)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open log: %w", err)
	}
	defer logFile.Close()
	readyHandle, err := os.CreateTemp(dataDir, ".ready-*")
	if err != nil {
		return err
	}
	readyPath := readyHandle.Name()
	_ = readyHandle.Close()
	_ = os.Remove(readyPath)
	defer os.Remove(readyPath)

	cmd := exec.Command(executable, "serve", "--addr", address, "--port", strconv.Itoa(port), "--data-dir", dataDir)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Env = append(os.Environ(), "TERMINAX_READY_FILE="+readyPath)
	spawnDetached(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start terminax: %w", err)
	}
	_ = logFile.Close()

	exitCh := make(chan error, 1)
	go func() {
		exitCh <- cmd.Wait()
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if data, err := os.ReadFile(readyPath); err == nil {
			text := strings.TrimSpace(string(data))
			if text == "ok" {
				fmt.Printf("terminax started (pid %d): %s\n", cmd.Process.Pid, panelURL(address, port))
				fmt.Printf("log: %s\n", logPath)
				return nil
			}
			if message, ok := strings.CutPrefix(text, "error:"); ok {
				return errors.New(strings.TrimSpace(message))
			}
		}
		select {
		case err := <-exitCh:
			if err != nil {
				return fmt.Errorf("terminax exited before starting: %v (see %s)", err, logPath)
			}
			return fmt.Errorf("terminax exited before starting (see %s)", logPath)
		default:
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			return fmt.Errorf("timed out waiting for terminax to start (see %s)", logPath)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func controlDaemon(dataDir, action string) (daemonState, error) {
	state, err := loadDaemonState(dataDir)
	if err != nil {
		return state, err
	}
	if !processAlive(state.PID) {
		_ = os.Remove(daemonStatePath(dataDir))
		return state, errNotRunning
	}
	request, err := http.NewRequest(http.MethodPost, state.controlURL(action), nil)
	if err != nil {
		return state, err
	}
	request.Header.Set("Authorization", "Bearer "+state.Token)
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return state, fmt.Errorf("cannot reach terminax (pid %d): %w", state.PID, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		var payload struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &payload)
		message := payload.Error
		if message == "" {
			message = strings.TrimSpace(string(body))
		}
		if message == "" {
			message = response.Status
		}
		return state, fmt.Errorf("%s failed: %s", action, message)
	}
	return state, nil
}

func runReload(dataDir string) error {
	if _, err := controlDaemon(dataDir, "reload"); err != nil {
		return err
	}
	fmt.Println("reloaded")
	return nil
}

func runStop(dataDir string) error {
	state, err := controlDaemon(dataDir, "stop")
	if err != nil {
		return err
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		if _, err := os.Stat(daemonStatePath(dataDir)); errors.Is(err, os.ErrNotExist) {
			fmt.Println("stopped")
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for terminax (pid %d) to stop", state.PID)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
