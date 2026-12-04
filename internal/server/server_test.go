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
	serverSession, err := New(client).Connect(context.Background(), serverTransport, nil)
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
		Name: "clusters.list",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError {
		t.Fatal("tool result did not report the upstream 403 as an error")
	}
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
