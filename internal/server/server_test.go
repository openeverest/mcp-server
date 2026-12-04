// Copyright (C) 2026 The OpenEverest Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/openeverest/mcp-server/internal/config"
	"github.com/openeverest/mcp-server/internal/openeverest"
	"github.com/openeverest/mcp-server/internal/permission"
)

func TestServerListsAndCallsReadOnlyTools(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/v1/clusters":
			_, _ = io.WriteString(w, `{"items":[{"name":"prod"}]}`)
		case "/v1/clusters/prod/namespaces/demo/instances/db-1":
			_, _ = io.WriteString(w, `{"metadata":{"name":"db-1"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	cfg := config.Config{
		OpenEverestURL: api.URL,
		AccessToken:    "token",
		RequestTimeout: time.Second,
	}
	client, err := openeverest.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := New(client).Connect(context.Background(), serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer serverSession.Close()

	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	clientSession, err := mcpClient.Connect(context.Background(), clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer clientSession.Close()

	tools, err := clientSession.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(tools.Tools))
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("tool %q is not marked read-only", tool.Name)
		}
	}
	sort.Strings(names)
	want := []string{
		"clusters.get",
		"clusters.list",
		"events.list",
		"instances.get",
		"instances.list",
		"namespaces.list",
		"plugins.discover",
		"providers.get",
		"providers.list",
	}
	if got, wantJSON := mustJSON(t, names), mustJSON(t, want); got != wantJSON {
		t.Fatalf("tools = %s, want %s", got, wantJSON)
	}

	result, err := clientSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "instances.get",
		Arguments: map[string]any{
			"cluster":   "prod",
			"namespace": "demo",
			"name":      "db-1",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("tool returned an error: %#v", result.Content)
	}
	data, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structured content = %T: %#v", result.StructuredContent, result.StructuredContent)
	}
	if data["metadata"].(map[string]any)["name"] != "db-1" {
		t.Fatalf("structured content = %#v", data)
	}
}

func TestServerReturnsUpstreamErrorsAsToolErrors(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"forbidden"}`)
	}))
	defer api.Close()
	client, err := openeverest.NewClient(config.Config{
		OpenEverestURL: api.URL,
		AccessToken:    "token",
		RequestTimeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := New(client, WithPermissionCeiling(permission.Operate)).
		Connect(context.Background(), serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer serverSession.Close()
	clientSession, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).
		Connect(context.Background(), clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer clientSession.Close()

	result, err := clientSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "instances.create",
		Arguments: map[string]any{
			"cluster":   "prod",
			"namespace": "demo",
			"body":      map[string]any{"kind": "Instance"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError {
		t.Fatal("tool result did not report the upstream 403 as an error")
	}
}

func TestServerPermissionCeilings(t *testing.T) {
	client, err := openeverest.NewClient(config.Config{
		OpenEverestURL: "https://everest.example.test",
		AccessToken:    "token",
		RequestTimeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		ceiling permission.Level
		count   int
		present []string
		absent  []string
	}{
		{
			ceiling: permission.Read,
			count:   9,
			absent:  []string{"instances.create", "restores.create", "backup_storages.create", "instances.delete"},
		},
		{
			ceiling: permission.Operate,
			count:   12,
			present: []string{"instances.create"},
			absent:  []string{"restores.create", "backup_storages.create", "instances.delete"},
		},
		{
			ceiling: permission.Restore,
			count:   13,
			present: []string{"restores.create"},
			absent:  []string{"backup_storages.create", "instances.delete"},
		},
		{
			ceiling: permission.Configuration,
			count:   17,
			present: []string{"backup_storages.create"},
			absent:  []string{"instances.delete"},
		},
		{
			ceiling: permission.Destructive,
			count:   22,
			present: []string{"instances.delete"},
		},
	}
	for _, test := range tests {
		t.Run(test.ceiling.String(), func(t *testing.T) {
			tools := listTools(t, New(client, WithPermissionCeiling(test.ceiling)))
			names := toolNames(tools)
			if len(names) != test.count {
				t.Fatalf("tool count = %d, want %d (%v)", len(names), test.count, names)
			}
			for _, name := range test.present {
				if !contains(names, name) {
					t.Errorf("tool %q is not registered: %v", name, names)
				}
			}
			for _, name := range test.absent {
				if contains(names, name) {
					t.Errorf("tool %q is unexpectedly registered: %v", name, names)
				}
			}
		})
	}
}

func TestMutationToolAnnotationsAndRequest(t *testing.T) {
	var called bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if r.Method != http.MethodDelete {
			t.Errorf("method = %s", r.Method)
		}
		if r.URL.Path != "/v1/clusters/prod/namespaces/demo/instances/db-1" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("dryRun") != "All" || r.URL.Query().Get("deletionPolicy") != "Orphan" {
			t.Errorf("query = %v", r.URL.Query())
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer api.Close()
	client, err := openeverest.NewClient(config.Config{
		OpenEverestURL: api.URL,
		AccessToken:    "token",
		RequestTimeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}

	tool := findTool(t, listTools(t, New(client, WithPermissionCeiling(permission.Destructive))), "instances.delete")
	if tool.Annotations == nil || tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint == nil ||
		!*tool.Annotations.DestructiveHint || !tool.Annotations.IdempotentHint {
		t.Fatalf("annotations = %#v", tool.Annotations)
	}
	if got := tool.Meta["openeverest.permission"]; got != "destructive" {
		t.Fatalf("permission metadata = %#v", got)
	}

	session, clientSession := connect(t, New(client, WithPermissionCeiling(permission.Destructive)))
	defer session.Close()
	defer clientSession.Close()
	result, err := clientSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "instances.delete",
		Arguments: map[string]any{
			"cluster":        "prod",
			"namespace":      "demo",
			"name":           "db-1",
			"dryRun":         true,
			"deletionPolicy": "Orphan",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || !called {
		t.Fatalf("result = %#v, called = %t", result, called)
	}
}

func listTools(t *testing.T, server *mcp.Server) []*mcp.Tool {
	t.Helper()
	session, clientSession := connect(t, server)
	defer session.Close()
	defer clientSession.Close()
	result, err := clientSession.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return result.Tools
}

func connect(t *testing.T, server *mcp.Server) (*mcp.ServerSession, *mcp.ClientSession) {
	t.Helper()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(context.Background(), serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	clientSession, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).
		Connect(context.Background(), clientTransport, nil)
	if err != nil {
		serverSession.Close()
		t.Fatal(err)
	}
	return serverSession, clientSession
}

func toolNames(tools []*mcp.Tool) []string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	return names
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

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
