package main

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

type Config struct {
	URL                  string                    `json:"url"`
	Model                string                    `json:"model"`
	MaxTurns             int                       `json:"maxTurns"`
	Models               map[string]map[string]any `json:"models"`
	ContextWindow        int                       `json:"contextWindow"`
	AutoCompactThreshold float64                   `json:"autoCompactThreshold"`
}

func configPath(flagValue, cwd string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	local := filepath.Join(cwd, ".pigo", "config.json")
	if ok, err := exists(local); ok || err != nil {
		return local, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	global := filepath.Join(home, ".pigo", "config.json")
	if ok, err := exists(global); ok || err != nil {
		return global, err
	}
	return "", fmt.Errorf("no config found (checked %s and %s)", local, global)
}

func exists(path string) (bool, error) {
	_, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func loadConfig(path string) (Config, error) {
	var cfg Config
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg, json.RejectUnknownMembers(true)); err != nil {
		return cfg, err
	}
	if _, ok := cfg.Models[cfg.Model]; !ok {
		return cfg, fmt.Errorf("model %q not found in models", cfg.Model)
	}
	if cfg.AutoCompactThreshold < 0 || cfg.AutoCompactThreshold >= 1 {
		return cfg, fmt.Errorf("autoCompactThreshold must be in [0, 1), got %v", cfg.AutoCompactThreshold)
	}
	return cfg, nil
}
