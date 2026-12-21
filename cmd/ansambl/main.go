package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"ansambl/internal/discovery"
	"ansambl/internal/runner"
	"ansambl/internal/server"
	"ansambl/internal/store"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "ansambl: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("ansambl", flag.ContinueOnError)
	dir := fs.String("dir", ".", "Target Ansible repository directory")
	addr := fs.String("addr", "127.0.0.1", "Bind host address")
	port := fs.Int("port", 8787, "Bind port (0 selects an ephemeral port)")
	noOpen := fs.Bool("no-open", false, "Disable opening the browser on startup")
	showVersion := fs.Bool("version", false, "Print version and exit")

	if err := fs.Parse(args); err != nil {
		return err
	}

	if *showVersion {
		fmt.Printf("ansambl %s\n", server.Version)
		return nil
	}

	if *port < 0 || *port > 65535 {
		return fmt.Errorf("invalid port %d", *port)
	}

	absDir, err := filepath.Abs(*dir)
	if err != nil {
		return fmt.Errorf("resolve directory: %w", err)
	}
	info, err := os.Stat(absDir)
	if err != nil {
		return fmt.Errorf("stat %s: %w", absDir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", absDir)
	}

	if !server.IsLoopbackAddr(*addr) {
		fmt.Fprintf(os.Stderr, "WARNING: binding to non-loopback address %q exposes local Ansible execution on the network.\n", *addr)
	}

	listenAddr := net.JoinHostPort(*addr, strconv.Itoa(*port))
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", listenAddr, err)
	}
	defer ln.Close()

	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return fmt.Errorf("unexpected listener address %T", ln.Addr())
	}
	actualPort := tcpAddr.Port

	disc := discovery.NewService(absDir, nil)
	mgr := runner.NewManager(absDir)
	st, err := store.New(absDir, "")
	if err != nil {
		fmt.Fprintf(os.Stderr, "WARNING: local XDG storage unavailable (%v); history and local presets disabled.\n", err)
	}
	srv := server.New(server.Options{
		BindHost:  *addr,
		BindPort:  actualPort,
		Discovery: disc,
		Runner:    mgr,
		Store:     st,
	})

	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	displayHost := *addr
	if displayHost == "0.0.0.0" || displayHost == "::" || displayHost == "" {
		displayHost = "127.0.0.1"
	}
	urlStr := fmt.Sprintf("http://%s", net.JoinHostPort(displayHost, strconv.Itoa(actualPort)))

	fmt.Printf("ansambl %s serving %s\n", server.Version, absDir)
	fmt.Printf("listening on %s\n", urlStr)

	if !*noOpen {
		go openBrowser(urlStr)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		errCh <- httpServer.Serve(ln)
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		mgr.Shutdown(shutdownCtx)
		_ = httpServer.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func openBrowser(rawURL string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", rawURL)
	case "linux":
		cmd = exec.Command("xdg-open", rawURL)
	default:
		return
	}
	_ = cmd.Start()
}
