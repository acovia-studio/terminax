package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"

	"acovia.net/terminax/internal/core"
	"github.com/fovlin/opt"
)

const (
	version     = "0.1.0"
	defaultPort = "23333"
	defaultAddr = "127.0.0.1"

	passwdUsage  = "terminax passwd <username> [--data-dir <dir>]"
	deluserUsage = "terminax deluser <username> [--data-dir <dir>]"
	usersUsage   = "terminax users [--data-dir <dir>]"
)

func main() {
	if err := run(); err != nil {
		log.Printf("[ERROR] %v", err)
		os.Exit(1)
	}
}

func run() (err error) {
	readyFile := os.Getenv("TERMINAX_READY_FILE")
	if readyFile != "" {
		defer func() {
			if err != nil {
				_ = os.WriteFile(readyFile, []byte("error: "+err.Error()+"\n"), 0o600)
			}
		}()
	}

	var (
		address     string
		port        string
		dataDir     string
		help        bool
		showVersion bool
	)
	parser := opt.New()
	parser.StringVar(&address, "", "addr", defaultAddr)
	parser.StringVar(&port, "", "port", defaultPort)
	parser.StringVar(&dataDir, "", "data-dir", "")
	parser.BoolSwitch(&help, "", "help")
	parser.BoolSwitch(&showVersion, "", "version")
	if err := parser.Parse(os.Args[1:]); err != nil {
		return err
	}
	args := parser.Args()
	command := "run"
	if len(args) > 0 {
		command = args[0]
		args = args[1:]
	}
	if showVersion {
		fmt.Println("terminax", version)
		return nil
	}
	if help {
		usage := map[string]func(){
			"passwd":  printPasswdUsage,
			"deluser": printDelUserUsage,
			"users":   printUsersUsage,
		}
		if print, ok := usage[command]; ok {
			print()
		} else {
			printUsage()
		}
		return nil
	}
	if dataDir == "" {
		dataDir = core.DefaultDataDir()
	}
	if absolute, err := filepath.Abs(dataDir); err == nil {
		dataDir = absolute
	}

	commands := map[string]func([]string) error{
		"run": func(args []string) error {
			if err := requireNoArgs(args); err != nil {
				return err
			}
			return runProcess(address, port, dataDir, false)
		},
		"serve": func(args []string) error {
			if err := requireNoArgs(args); err != nil {
				return err
			}
			return runProcess(address, port, dataDir, true)
		},
		"reload": func(args []string) error {
			if err := requireNoArgs(args); err != nil {
				return err
			}
			return runReload(dataDir)
		},
		"stop": func(args []string) error {
			if err := requireNoArgs(args); err != nil {
				return err
			}
			return runStop(dataDir)
		},
		"users": func(args []string) error {
			if err := requireNoArgs(args); err != nil {
				return err
			}
			return runUsers(dataDir)
		},
		"passwd": func(args []string) error {
			if len(args) != 1 {
				return fmt.Errorf("usage: %s", passwdUsage)
			}
			return runPasswd(args[0], dataDir)
		},
		"deluser": func(args []string) error {
			if len(args) != 1 {
				return fmt.Errorf("usage: %s", deluserUsage)
			}
			return runDelUser(args[0], dataDir)
		},
	}
	handle, ok := commands[command]
	if !ok {
		return fmt.Errorf("unknown command: %s (run `terminax --help`)", command)
	}
	return handle(args)
}

func requireNoArgs(args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("unexpected argument: %s", args[0])
	}
	return nil
}

func runProcess(address, port, dataDir string, foreground bool) error {
	number, err := parsePort(port)
	if err != nil {
		return err
	}
	if foreground {
		return runServe(address, number, dataDir)
	}
	return runDaemon(address, number, dataDir)
}

func parsePort(text string) (int, error) {
	number, err := strconv.Atoi(text)
	if err != nil || number < 1 || number > 65535 {
		return 0, fmt.Errorf("invalid port: %s", text)
	}
	return number, nil
}

func printUsage() {
	fmt.Fprintln(os.Stderr, "usage:")
	fmt.Fprintln(os.Stderr, "  terminax [options]                        start the background daemon")
	fmt.Fprintln(os.Stderr, "  terminax run [options]                    same as terminax")
	fmt.Fprintln(os.Stderr, "  terminax serve [options]                  run in the foreground")
	fmt.Fprintln(os.Stderr, "  terminax reload [--data-dir <dir>]        reload instances and credentials")
	fmt.Fprintln(os.Stderr, "  terminax stop [--data-dir <dir>]          stop the background daemon")
	fmt.Fprintln(os.Stderr, "  terminax users [--data-dir <dir>]         list panel users")
	fmt.Fprintln(os.Stderr, "  terminax passwd <username> [--data-dir <dir>]  create or update a user")
	fmt.Fprintln(os.Stderr, "  terminax deluser <username> [--data-dir <dir>]  remove a user")
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, "options:")
	fmt.Fprintf(os.Stderr, "  --addr <ip>       listen address (default %s)\n", defaultAddr)
	fmt.Fprintf(os.Stderr, "  --port <port>     listen port (default %s)\n", defaultPort)
	fmt.Fprintln(os.Stderr, "  --data-dir <dir>  data directory")
	fmt.Fprintln(os.Stderr, "  --version         print version")
	fmt.Fprintln(os.Stderr, "  --help            show this help")
}
