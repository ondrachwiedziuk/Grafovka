// Grafovka is a web interface for an outdoor game about conquering nodes of a graph.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"
)

// All files are in the working directory. Backups are in the directory backups.
const (
	configFile = "config.json"
	gameFile   = "game.json"
	rulesFile  = "rules.md"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	backup := flag.String("restore", "", "replace the current game with this backup and exit")
	flag.Parse()
	cfg, err := loadConfig(configFile)
	if err != nil {
		return err
	}
	if *backup != "" {
		store, err := openStore(ctx, cfg.DatabaseURL)
		if err != nil {
			return err
		}
		defer store.db.Close()
		return restore(ctx, store, *backup, gameFile, "backups")
	}
	store, err := waitForStore(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer store.db.Close()
	app, err := newApp(ctx, cfg, gameFile, store)
	if err != nil {
		return err
	}
	go app.run(ctx)
	go app.runBackups(ctx)

	// No WriteTimeout, because the stream of states never ends. It has its own deadlines.
	server := &http.Server{
		Addr:              cfg.Listen,
		Handler:           app.handler(ctx),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	go func() {
		<-ctx.Done()
		timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(timeout)
	}()
	log.Printf("listening on %s, public address is %s", cfg.Listen, cfg.BaseURL)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// waitForStore gives the database half a minute to start, as they often start together.
func waitForStore(ctx context.Context, url string) (*Store, error) {
	for deadline := time.Now().Add(30 * time.Second); ; {
		store, err := openStore(ctx, url)
		if err == nil || time.Now().After(deadline) {
			return store, err
		}
		log.Printf("waiting for the database: %v", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}
