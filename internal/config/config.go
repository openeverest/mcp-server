// Copyright (C) 2026 The OpenEverest Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package config

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/openeverest/mcp-server/internal/permission"
)

type Config struct {
	OpenEverestURL string
	AccessToken    string
	RefreshToken   string
	Username       string
	Password       string
	RequestTimeout time.Duration
	Permission     permission.Level
}

func FromEnv(getenv func(string) string) (Config, error) {
	cfg := Config{
		OpenEverestURL: getenv("OPENEVEREST_URL"),
		AccessToken:    getenv("OPENEVEREST_ACCESS_TOKEN"),
		RefreshToken:   getenv("OPENEVEREST_REFRESH_TOKEN"),
		Username:       getenv("OPENEVEREST_USERNAME"),
		Password:       getenv("OPENEVEREST_PASSWORD"),
		RequestTimeout: 30 * time.Second,
	}
	ceiling := getenv("OPENEVEREST_PERMISSION_CEILING")
	if ceiling == "" {
		ceiling = permission.Read.String()
	}
	parsedCeiling, err := permission.Parse(ceiling)
	if err != nil {
		return Config{}, err
	}
	cfg.Permission = parsedCeiling
	if value := getenv("OPENEVEREST_REQUEST_TIMEOUT"); value != "" {
		timeout, err := time.ParseDuration(value)
		if err != nil || timeout <= 0 {
			return Config{}, fmt.Errorf("OPENEVEREST_REQUEST_TIMEOUT must be a positive duration: %q", value)
		}
		cfg.RequestTimeout = timeout
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) Validate() error {
	rawURL := strings.TrimSpace(c.OpenEverestURL)
	if rawURL == "" {
		return fmt.Errorf("OPENEVEREST_URL is required")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return fmt.Errorf("OPENEVEREST_URL must be an absolute URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("OPENEVEREST_URL scheme must be http or https")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("OPENEVEREST_URL cannot contain a query or fragment")
	}
	if (c.Username == "") != (c.Password == "") {
		return fmt.Errorf("OPENEVEREST_USERNAME and OPENEVEREST_PASSWORD must be configured together")
	}
	if c.AccessToken == "" && c.RefreshToken == "" && c.Username == "" {
		return fmt.Errorf("configure OPENEVEREST_ACCESS_TOKEN, OPENEVEREST_REFRESH_TOKEN, or username and password")
	}
	if c.RequestTimeout < 0 {
		return fmt.Errorf("request timeout cannot be negative")
	}
	if c.Permission < permission.Read || c.Permission > permission.Admin {
		return fmt.Errorf("invalid OpenEverest permission ceiling %d", c.Permission)
	}
	return nil
}
