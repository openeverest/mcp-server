// Copyright (C) 2026 The OpenEverest Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package plugins

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/openeverest/mcp-server/internal/permission"
)

// ManifestVersion is the only plugin MCP manifest version this server
// accepts. It is experimental: the format may change after OpenEverest
// 2.0.0, and a later release may accept "v1" alongside it.
const ManifestVersion = "v1alpha1"
const ManifestPath = "/mcp/manifest.json"

var namePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

type Manifest struct {
	Version string      `json:"version"`
	Tools   []Operation `json:"tools"`
}

type Operation struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Permission  string          `json:"permission"`
	Method      string          `json:"method"`
	Path        string          `json:"path"`
	InputSchema json.RawMessage `json:"inputSchema"`
	PathParams  []string        `json:"pathParams,omitempty"`
	QueryParams []string        `json:"queryParams,omitempty"`
	BodyField   string          `json:"bodyField,omitempty"`
	Destructive bool            `json:"destructive,omitempty"`
	Idempotent  bool            `json:"idempotent,omitempty"`
	resolved    *jsonschema.Resolved
	required    permission.Level
}

func (m *Manifest) Validate() error {
	if m.Version != ManifestVersion {
		return fmt.Errorf("unsupported plugin MCP manifest version %q: "+
			"this server accepts only %q, an experimental version that may "+
			"change after OpenEverest 2.0.0; a later release may accept "+
			"\"v1\" alongside it", m.Version, ManifestVersion)
	}
	names := map[string]struct{}{}
	for index := range m.Tools {
		operation := &m.Tools[index]
		if !namePattern.MatchString(operation.Name) {
			return fmt.Errorf("tool %d has invalid name %q", index, operation.Name)
		}
		if _, exists := names[operation.Name]; exists {
			return fmt.Errorf("tool %q is duplicated", operation.Name)
		}
		names[operation.Name] = struct{}{}
		if operation.Description == "" {
			return fmt.Errorf("tool %q is missing a description", operation.Name)
		}
		required, err := permission.Parse(operation.Permission)
		if err != nil {
			return fmt.Errorf("tool %q: %w", operation.Name, err)
		}
		operation.required = required
		switch operation.Method {
		case "GET", "POST", "PUT", "PATCH", "DELETE":
		default:
			return fmt.Errorf("tool %q uses unsupported method %q", operation.Name, operation.Method)
		}
		if err := validateRelativePath(operation.Path, operation.PathParams); err != nil {
			return fmt.Errorf("tool %q: %w", operation.Name, err)
		}
		schema := new(jsonschema.Schema)
		if len(operation.InputSchema) == 0 {
			return fmt.Errorf("tool %q is missing inputSchema", operation.Name)
		}
		if err := json.Unmarshal(operation.InputSchema, schema); err != nil {
			return fmt.Errorf("tool %q has invalid inputSchema: %w", operation.Name, err)
		}
		resolved, err := schema.Resolve(nil)
		if err != nil {
			return fmt.Errorf("tool %q has invalid inputSchema: %w", operation.Name, err)
		}
		operation.resolved = resolved
	}
	return nil
}

func validateRelativePath(path string, params []string) error {
	if path == "" || path[0] != '/' || strings.Contains(path, "?") || strings.Contains(path, "#") {
		return fmt.Errorf("path must be an absolute plugin-relative path without a query or fragment")
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == ".." {
			return fmt.Errorf("path cannot contain parent traversal")
		}
	}
	remaining := path
	for _, param := range params {
		if !namePattern.MatchString(param) {
			return fmt.Errorf("invalid path parameter %q", param)
		}
		placeholder := "{" + param + "}"
		if !strings.Contains(path, placeholder) {
			return fmt.Errorf("path parameter %q is not present in path", param)
		}
		remaining = strings.ReplaceAll(remaining, placeholder, "")
	}
	if strings.Contains(remaining, "{") || strings.Contains(remaining, "}") {
		return fmt.Errorf("path contains an undeclared parameter")
	}
	return nil
}
