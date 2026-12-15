package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"acovia.net/terminax/internal/auth"
	"golang.org/x/term"
)

func runPasswd(username, dataDir string) error {
	password, err := readNewPassword()
	if err != nil {
		return err
	}
	store := auth.NewStore(dataDir)
	if err := store.SetPassword(username, password); err != nil {
		return err
	}
	fmt.Printf("login updated for %q in %s\n", strings.TrimSpace(username), dataDir)
	return nil
}

func runDelUser(username, dataDir string) error {
	store := auth.NewStore(dataDir)
	if err := store.DeleteUser(username); err != nil {
		return err
	}
	fmt.Printf("login removed for %q in %s\n", strings.TrimSpace(username), dataDir)
	remaining, err := store.Users()
	if err == nil && len(remaining) == 0 {
		fmt.Fprintf(os.Stderr, "warning: no users remain; run `terminax passwd <username> --data-dir %s` before signing in\n", dataDir)
	}
	return nil
}

func runUsers(dataDir string) error {
	users, err := auth.NewStore(dataDir).Users()
	if err != nil {
		return err
	}
	if len(users) == 0 {
		fmt.Println("no users")
		return nil
	}
	for _, username := range users {
		fmt.Println(username)
	}
	return nil
}

func readNewPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		reader := bufio.NewReader(os.Stdin)
		line, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	first, err := readSecret(fd, "Password: ")
	if err != nil {
		return "", err
	}
	second, err := readSecret(fd, "Confirm password: ")
	if err != nil {
		return "", err
	}
	if string(first) != string(second) {
		return "", errors.New("passwords do not match")
	}
	return string(first), nil
}

func readSecret(fd int, prompt string) ([]byte, error) {
	fmt.Fprint(os.Stderr, prompt)
	value, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return nil, err
	}
	return value, nil
}

func printPasswdUsage() {
	fmt.Fprintln(os.Stderr, "usage: "+passwdUsage)
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, "creates or updates one user in the panel data directory, keeping other users.")
	fmt.Fprintln(os.Stderr, "use the same --data-dir as the panel when it is not the default.")
	fmt.Fprintln(os.Stderr, "reads the password from the terminal, or from one line on stdin")
}

func printUsersUsage() {
	fmt.Fprintln(os.Stderr, "usage: "+usersUsage)
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, "lists panel usernames, one per line")
}

func printDelUserUsage() {
	fmt.Fprintln(os.Stderr, "usage: "+deluserUsage)
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, "removes one user from the panel data directory, keeping other users.")
	fmt.Fprintln(os.Stderr, "run `terminax reload` to sign that user out of a running daemon.")
}
