package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"

	"acovia.net/terminax/internal/app"
	"acovia.net/terminax/internal/web"
)

func runServe(address string, port int, dataDir string) error {
	application, err := app.Open(dataDir, version)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(address, strconv.Itoa(port)))
	if err != nil {
		application.Close()
		return fmt.Errorf("listen on %s:%d: %w", address, port, err)
	}
	defer listener.Close()
	users, _ := application.Auth.Load()

	actualPort := listener.Addr().(*net.TCPAddr).Port
	token, err := newControlToken()
	if err != nil {
		return err
	}
	state := daemonState{PID: os.Getpid(), Addr: address, Port: actualPort, Token: token}
	if err := writeDaemonState(dataDir, state); err != nil {
		return err
	}
	defer func() {
		application.Close()
		removeDaemonState(dataDir, state)
	}()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := web.New(application)
	server.SetControl(token, cancel)

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, terminationSignals()...)
	defer signal.Stop(signals)
	go func() {
		select {
		case <-signals:
			cancel()
		case <-ctx.Done():
		}
	}()

	log.Printf("[INFO] terminax panel: %s", panelURL(address, actualPort))
	log.Printf("[INFO] data directory: %s", dataDir)
	log.Printf("[INFO] login enabled for %d user(s)", len(users))
	if !isLoopback(address) {
		log.Printf("[WARN] listening on a non-loopback address over plain HTTP; put a TLS reverse proxy in front so passwords are not sent in clear text")
	}
	if readyFile := os.Getenv("TERMINAX_READY_FILE"); readyFile != "" {
		if err := os.WriteFile(readyFile, []byte("ok\n"), 0o600); err != nil {
			return err
		}
		_ = os.Unsetenv("TERMINAX_READY_FILE")
	}
	return server.Serve(ctx, listener)
}

func newControlToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func panelURL(address string, port int) string {
	host := address
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::", "[::]":
		host = "::1"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/"
}

func isLoopback(address string) bool {
	if address == "localhost" {
		return true
	}
	ip := net.ParseIP(address)
	return ip != nil && ip.IsLoopback()
}
