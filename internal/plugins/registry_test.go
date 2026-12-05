// Copyright (C) 2026 The OpenEverest Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package plugins

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/openeverest/mcp-server/internal/config"
	"github.com/openeverest/mcp-server/internal/openeverest"
	"github.com/openeverest/mcp-server/internal/permission"
)

func TestRegistryDiscoversAndRevalidatesPluginTools(t *testing.T) {
	var enabled atomic.Bool
	enabled.Store(true)
	var allowed atomic.Bool
	allowed.Store(true)
	var pluginCalls atomic.Int32

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/clusters/prod/plugins":
			if enabled.Load() {
				_, _ = io.WriteString(w, `[{"name":"search","version":"1.2.3"}]`)
			} else {
				_, _ = io.WriteString(w, `[]`)
			}
		case "/v1/permissions":
			if allowed.Load() {
				_, _ = io.WriteString(w, `{"enabled":true,"permissions":[["alice","plugin/search","use","*"]]}`)
			} else {
				_, _ = io.WriteString(w, `{"enabled":true,"permissions":[]}`)
			}
		case "/v1/clusters/prod/plugins/search/mcp/manifest.json":
			_, _ = io.WriteString(w, testManifest)
		case "/v1/clusters/prod/plugins/search/items/db-1":
			pluginCalls.Add(1)
			if r.URL.Query().Get("limit") != "5" {
				t.Errorf("limit = %q", r.URL.Query().Get("limit"))
			}
			_, _ = io.WriteString(w, `{"items":[{"name":"db-1"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	session, clientSession := newTestSession(t, api.URL, permission.Read)
	defer session.Close()
	defer clientSession.Close()

	result, err := clientSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "plugins.discover",
		Arguments: map[string]any{"cluster": "prod"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("discovery failed: %#v", result.Content)
	}
	tools, err := clientSession.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	lookup := findTool(t, tools.Tools, "plugin.prod.search.lookup")
	if lookup.Annotations == nil || !lookup.Annotations.ReadOnlyHint {
		t.Fatalf("lookup annotations = %#v", lookup.Annotations)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "plugin.prod.search.create" {
			t.Fatal("operate plugin tool was exposed above the read ceiling")
		}
	}

	lookupResult, err := clientSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "plugin.prod.search.lookup",
		Arguments: map[string]any{
			"name":  "db-1",
			"limit": 5,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if lookupResult.IsError || pluginCalls.Load() != 1 {
		t.Fatalf("lookup result = %#v, error = %s, calls = %d",
			lookupResult, textContent(lookupResult), pluginCalls.Load())
	}

	allowed.Store(false)
	lookupResult, err = clientSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "plugin.prod.search.lookup",
		Arguments: map[string]any{"name": "db-1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !lookupResult.IsError || pluginCalls.Load() != 1 {
		t.Fatalf("RBAC revocation did not fail closed: %#v, error = %s, calls = %d",
			lookupResult, textContent(lookupResult), pluginCalls.Load())
	}

	allowed.Store(true)
	enabled.Store(false)
	result, err = clientSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "plugins.discover",
		Arguments: map[string]any{"cluster": "prod"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("refresh failed: %#v", result.Content)
	}
	tools, err = clientSession.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "plugin.prod.search.lookup" {
			t.Fatal("disabled plugin tool remained registered")
		}
	}
}

func TestRegistryRequiresPluginUsePermission(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/clusters/prod/plugins":
			_, _ = io.WriteString(w, `[{"name":"search"}]`)
		case "/v1/permissions":
			_, _ = io.WriteString(w, `{"enabled":true,"permissions":[["alice","plugins","read","prod/search"]]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	session, clientSession := newTestSession(t, api.URL, permission.Destructive)
	defer session.Close()
	defer clientSession.Close()
	_, err := clientSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "plugins.discover",
		Arguments: map[string]any{"cluster": "prod"},
	})
	if err != nil {
		t.Fatal(err)
	}
	tools, err := clientSession.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "plugin.prod.search.lookup" {
			t.Fatal("plugin without use permission was registered")
		}
	}
}

func TestManifestRejectsUnsafePaths(t *testing.T) {
	manifest := Manifest{
		Version: ManifestVersion,
		Tools: []Operation{{
			Name:        "unsafe",
			Description: "unsafe",
			Permission:  "read",
			Method:      http.MethodGet,
			Path:        "/../secret",
			InputSchema: json.RawMessage(`{"type":"object"}`),
		}},
	}
	if err := manifest.Validate(); err == nil {
		t.Fatal("manifest accepted path traversal")
	}
}

func TestAllowsPluginPatterns(t *testing.T) {
	permissions := userPermissions{
		Enabled: true,
		Permissions: [][]string{
			{"alice", "plugin/*", "use", "*"},
		},
	}
	if !allowsPlugin(permissions, "prod", "search") {
		t.Fatal("wildcard plugin use permission was rejected")
	}
	permissions.Permissions = [][]string{{"alice", "plugins", "*", "prod/*"}}
	if !allowsPlugin(permissions, "prod", "search") {
		t.Fatal("plugin admin permission was rejected")
	}
}

func newTestSession(t *testing.T, serverURL string, ceiling permission.Level) (*mcp.ServerSession, *mcp.ClientSession) {
	t.Helper()
	client, err := openeverest.NewClient(config.Config{
		OpenEverestURL: serverURL,
		AccessToken:    "token",
		RequestTimeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	New(server, client, ceiling).AddDiscoveryTool()
	serverSession, err := server.Connect(context.Background(), serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	clientSession, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil).
		Connect(context.Background(), clientTransport, nil)
	if err != nil {
		serverSession.Close()
		t.Fatal(err)
	}
	return serverSession, clientSession
}

func findTool(t *testing.T, tools []*mcp.Tool, name string) *mcp.Tool {
	t.Helper()
	for _, tool := range tools {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("tool %q not found", name)
	return nil
}

func textContent(result *mcp.CallToolResult) string {
	if len(result.Content) == 0 {
		return ""
	}
	text, _ := result.Content[0].(*mcp.TextContent)
	if text == nil {
		return ""
	}
	return text.Text
}

const testManifest = `{
  "version": "v1alpha1",
  "tools": [
    {
      "name": "lookup",
      "description": "Lookup an object",
      "permission": "read",
      "method": "GET",
      "path": "/items/{name}",
      "pathParams": ["name"],
      "queryParams": ["limit"],
      "inputSchema": {
        "type": "object",
        "properties": {
          "name": {"type": "string"},
          "limit": {"type": "integer"}
        },
        "required": ["name"],
        "additionalProperties": false
      }
    },
    {
      "name": "create",
      "description": "Create an object",
      "permission": "operate",
      "method": "POST",
      "path": "/items",
      "bodyField": "body",
      "inputSchema": {
        "type": "object",
        "properties": {
          "body": {"type": "object"}
        },
        "required": ["body"]
      }
    }
  ]
}`
