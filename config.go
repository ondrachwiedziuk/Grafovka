package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Config is config.json, the only place where the application is configured.
// Settings of the game itself live in game.json, see Game.
type Config struct {
	Listen        string `json:"listen"`         // address of the HTTP server, e.g. ":8000"
	BaseURL       string `json:"base_url"`       // public address, printed in the codes on labels
	DatabaseURL   string `json:"database_url"`   // postgres://user:password@host:port/database
	AdminPassword string `json:"admin_password"` // for the admin page
	Secret        string `json:"secret"`         // signs node codes and admin sessions
	FeedbackURL   string `json:"feedback_url"`   // optional link on the front page
	CodeType      string `json:"code_type"`      // codes on labels: "qr" (also if missing) or "aztec"
}

func loadConfig(path string) (Config, error) {
	var c Config
	f, err := os.Open(path)
	if err != nil {
		return c, fmt.Errorf("%w (start from config.example.json)", err)
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields() // a typo should not be silently ignored
	if err := d.Decode(&c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	if c.Listen == "" || c.BaseURL == "" || c.DatabaseURL == "" {
		return c, errors.New(path + ": listen, base_url and database_url are required")
	}
	if len(c.AdminPassword) < 8 || len(c.Secret) < 16 || strings.HasPrefix(c.Secret, "CHANGE") || strings.HasPrefix(c.AdminPassword, "CHANGE") {
		return c, errors.New(path + ": set your own admin_password (at least 8 characters) and secret (at least 16)")
	}
	if c.CodeType == "" {
		c.CodeType = "qr"
	}
	if c.CodeType != "qr" && c.CodeType != "aztec" {
		return c, errors.New(path + `: code_type has to be "qr" or "aztec"`)
	}
	return c, nil
}
