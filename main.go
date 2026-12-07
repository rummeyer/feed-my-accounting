// Package main is feed-my-accounting: a web interface with its schedule, on web.listen
// (default :8595). Everything runs from there — by hand or on schedule; there are no commands.
//
// Usage:
//
//	feed-my-accounting [--config path]                     the web interface
//	feed-my-accounting [--config path] --set-password NAME  a new password for NAME, typed in
//	feed-my-accounting --version
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/jobs"
	"feed-my-accounting/internal/web"

	"golang.org/x/term"
)

// setupLogging opens <exe-name>.log next to the executable and routes all
// module loggers to tee output to both stderr and the file. On failure,
// logs a warning to stderr and continues with stderr-only output.
func setupLogging() (io.Closer, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(exe)
	base := strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))
	path := filepath.Join(dir, base+".log")

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return nil, err
	}
	config.LogOut = io.MultiWriter(os.Stderr, f)
	jobs.SetModuleLogs(config.LogOut)
	return f, nil
}

// main serves the web interface with the configuration found — or, asked, sets a password.
func main() {
	configFlag := flag.String("config", "", "path to config.yaml (default: beside the program, or in the current directory)")
	version := flag.Bool("version", false, "print the version")
	setPassword := flag.String("set-password", "", "set a new password for this employee, typed in the terminal, and quit")
	flag.Parse()
	if *version {
		fmt.Printf("feed-my-accounting v%s\n", config.Version)
		return
	}
	// "serve", as service files before 2.0 have it, still serves; nothing else runs from here.
	if args := flag.Args(); len(args) > 1 || (len(args) == 1 && args[0] != "serve") {
		fmt.Fprintf(os.Stderr, "feed-my-accounting has no commands since 2.0: everything runs on the web interface, by hand or on schedule.\n\n")
		flag.Usage()
		os.Exit(2)
	}

	if closer, err := setupLogging(); err != nil {
		fmt.Fprintf(config.LogOut, "WARNING: could not open log file: %v\n", err)
	} else {
		defer closer.Close()
	}

	configPath := *configFlag
	if configPath == "" {
		found, err := config.FindConfigFile("config.yaml")
		if err != nil {
			fmt.Fprintf(config.LogOut, "Error loading config: %v\n", err)
			os.Exit(1)
		}
		configPath = found
	}
	if abs, err := filepath.Abs(configPath); err == nil {
		configPath = abs
	}

	if *setPassword != "" {
		if err := askPassword(configPath, *setPassword); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "Password for %s set.\n", *setPassword)
		return
	}
	if err := web.RunServe(configPath); err != nil {
		fmt.Fprintf(config.LogOut, "serve error: %v\n", err)
		os.Exit(1)
	}
}

// askPassword sets an employee's password from the terminal, typed twice and not shown — the
// way back in when it is forgotten: it never travels over the network.
func askPassword(configPath, name string) error {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("--set-password needs a terminal")
	}
	fmt.Fprintf(os.Stderr, "New password for %s (at least 8 characters): ", name)
	first, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return err
	}
	fmt.Fprint(os.Stderr, "Again: ")
	second, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return err
	}
	if string(first) != string(second) {
		return errors.New("the two differ — nothing changed")
	}
	return web.SetPassword(configPath, name, string(first))
}
