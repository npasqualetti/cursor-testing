package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"riftboundbulksorter/internal/app"
	"riftboundbulksorter/internal/catalog"
	"riftboundbulksorter/internal/decks"
	"riftboundbulksorter/internal/store"
	"riftboundbulksorter/web"
)

func init() {
	// The native window must be created and run on the main OS thread.
	runtime.LockOSThread()
}

func main() {
	dataDir := flag.String("data", "", "folder for the database and exports")
	addr := flag.String("addr", "127.0.0.1:0", "local listen address")
	flag.Parse()

	if err := run(*dataDir, *addr); err != nil {
		fatal(err)
		os.Exit(1)
	}
}

func run(dataDir, addr string) error {
	if dataDir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return err
		}
		dataDir = filepath.Join(base, "RiftboundBulkSorter")
	}
	dataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}

	st, err := store.Open(filepath.Join(dataDir, "riftbound.db"))
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer st.Close()

	bundled, err := catalog.Embedded()
	if err != nil {
		return err
	}
	if err := st.SeedCatalog(bundled); err != nil {
		return fmt.Errorf("loading cards: %w", err)
	}
	bundledDecks, err := decks.Embedded()
	if err != nil {
		return err
	}
	if err := st.SeedDecks(bundledDecks); err != nil {
		return fmt.Errorf("loading decks: %w", err)
	}

	a := app.New(st, dataDir, web.Files)
	a.Clipboard = copyToClipboard

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: a.Handler()}
	go srv.Serve(ln)
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.RunRefresher(ctx)

	return showWindow("http://"+ln.Addr().String()+a.Path(), dataDir)
}
