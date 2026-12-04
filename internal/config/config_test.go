// Copyright (C) 2026 The OpenEverest Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package config

import (
	"strings"
	"testing"
)

func TestFromEnv(t *testing.T) {
	cfg, err := FromEnv(mapEnv(map[string]string{
		"OPENEVEREST_URL":          "https://everest.example.test",
		"OPENEVEREST_ACCESS_TOKEN": "token",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OpenEverestURL != "https://everest.example.test" {
		t.Fatalf("OpenEverestURL = %q", cfg.OpenEverestURL)
	}
	if cfg.RequestTimeout.String() != "30s" {
		t.Fatalf("RequestTimeout = %s", cfg.RequestTimeout)
	}
	if cfg.Permission.String() != "read" {
		t.Fatalf("Permission = %s", cfg.Permission)
	}
}

func TestFromEnvReadsPermissionCeiling(t *testing.T) {
	cfg, err := FromEnv(mapEnv(map[string]string{
		"OPENEVEREST_URL":                "https://everest.example.test",
		"OPENEVEREST_ACCESS_TOKEN":       "token",
		"OPENEVEREST_PERMISSION_CEILING": "destructive",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Permission.String() != "destructive" {
		t.Fatalf("Permission = %s", cfg.Permission)
	}
}

func TestFromEnvRejectsInvalidConfiguration(t *testing.T) {
	tests := []struct {
		name   string
		values map[string]string
		error  string
	}{
		{
			name:  "missing URL",
			error: "OPENEVEREST_URL is required",
		},
		{
			name: "missing credentials",
			values: map[string]string{
				"OPENEVEREST_URL": "https://everest.example.test",
			},
			error: "configure OPENEVEREST_ACCESS_TOKEN",
		},
		{
			name: "incomplete password credentials",
			values: map[string]string{
				"OPENEVEREST_URL":      "https://everest.example.test",
				"OPENEVEREST_USERNAME": "alice",
			},
			error: "must be configured together",
		},
		{
			name: "URL with query",
			values: map[string]string{
				"OPENEVEREST_URL":          "https://everest.example.test?token=value",
				"OPENEVEREST_ACCESS_TOKEN": "token",
			},
			error: "cannot contain a query",
		},
		{
			name: "invalid timeout",
			values: map[string]string{
				"OPENEVEREST_URL":             "https://everest.example.test",
				"OPENEVEREST_ACCESS_TOKEN":    "token",
				"OPENEVEREST_REQUEST_TIMEOUT": "forever",
			},
			error: "must be a positive duration",
		},
		{
			name: "invalid permission ceiling",
			values: map[string]string{
				"OPENEVEREST_URL":                "https://everest.example.test",
				"OPENEVEREST_ACCESS_TOKEN":       "token",
				"OPENEVEREST_PERMISSION_CEILING": "everything",
			},
			error: "unknown OpenEverest permission ceiling",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := FromEnv(mapEnv(test.values))
			if err == nil || !strings.Contains(err.Error(), test.error) {
				t.Fatalf("error = %v, want error containing %q", err, test.error)
			}
		})
	}
}

func mapEnv(values map[string]string) func(string) string {
	return func(key string) string {
		return values[key]
	}
}
