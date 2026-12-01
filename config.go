package main

import (
	"encoding/json/v2"
	"fmt"
	"os"
)

type Config struct {
	URL      string                    `json:"url"`
	Model    string                    `json:"model"`
	MaxTurns int                       `json:"maxTurns"`
	Models   map[string]map[string]any `json:"models"`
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
	return cfg, nil
}
