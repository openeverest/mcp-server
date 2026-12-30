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
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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
		case "/v1/self-access-reviews":
			answerReview(t, w, r, func(reviewItem) string {
				if allowed.Load() {
					return `{"decision":"allowed"}`
				}
				return `{"decision":"denied"}`
			})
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
		case "/v1/self-access-reviews":
			answerReview(t, w, r, func(reviewItem) string { return `{"decision":"denied"}` })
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

// An OpenEverest without self-access reviews is asked GET /permissions,
// whose grants name plugin/<name>.
func TestRegistryFallsBackToPermissions(t *testing.T) {
	tests := map[string]http.HandlerFunc{
		"no review endpoint": http.NotFound,
		"usePlugin unknown": func(w http.ResponseWriter, r *http.Request) {
			answerReview(t, w, r, func(reviewItem) string {
				return `{"decision":"error","error":{"reason":"NotImplemented","field":"operation","message":"unknown operation \"usePlugin\""}}`
			})
		},
		"usePlugin invalid": func(w http.ResponseWriter, r *http.Request) {
			answerReview(t, w, r, func(reviewItem) string {
				return `{"decision":"error","error":{"reason":"InvalidRequest","field":"operation","message":"unknown operation \"usePlugin\""}}`
			})
		},
	}
	for name, reviews := range tests {
		t.Run(name, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/clusters/prod/plugins":
					_, _ = io.WriteString(w, `[{"name":"search"},{"name":"audit"}]`)
				case "/v1/self-access-reviews":
					reviews(w, r)
				case "/v1/permissions":
					_, _ = io.WriteString(w, `{"enabled":true,"permissions":[["alice","plugin/search","use","*"]]}`)
				case "/v1/clusters/prod/plugins/search/mcp/manifest.json":
					_, _ = io.WriteString(w, testManifest)
				default:
					http.NotFound(w, r)
				}
			}))
			defer api.Close()

			session, clientSession := newTestSession(t, api.URL, permission.Read)
			defer session.Close()
			defer clientSession.Close()
			got := discover(t, clientSession, "prod")
			if len(got.Tools) != 1 || got.Tools[0] != "plugin.prod.search.lookup" {
				t.Fatalf("tools = %v", got.Tools)
			}
			if len(got.SkippedByRBAC) != 1 || got.SkippedByRBAC[0] != "audit" {
				t.Fatalf("skipped by RBAC = %v", got.SkippedByRBAC)
			}
		})
	}
}

// A plugin OpenEverest could not answer for is skipped with the reason, and
// its tools refuse calls.
func TestRegistrySkipsUnansweredPlugins(t *testing.T) {
	var unavailable atomic.Bool
	var pluginCalls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/clusters/prod/plugins":
			_, _ = io.WriteString(w, `[{"name":"search"}]`)
		case "/v1/self-access-reviews":
			answerReview(t, w, r, func(reviewItem) string {
				if unavailable.Load() {
					return `{"decision":"error","error":{"reason":"Unavailable","message":"the policy is not loaded"}}`
				}
				return `{"decision":"allowed"}`
			})
		case "/v1/clusters/prod/plugins/search/mcp/manifest.json":
			_, _ = io.WriteString(w, testManifest)
		case "/v1/clusters/prod/plugins/search/items/db-1":
			pluginCalls.Add(1)
			_, _ = io.WriteString(w, `{}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	session, clientSession := newTestSession(t, api.URL, permission.Read)
	defer session.Close()
	defer clientSession.Close()
	if got := discover(t, clientSession, "prod"); len(got.Tools) != 1 {
		t.Fatalf("tools = %v", got.Tools)
	}

	unavailable.Store(true)
	result, err := clientSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "plugin.prod.search.lookup",
		Arguments: map[string]any{"name": "db-1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError || pluginCalls.Load() != 0 || !strings.Contains(textContent(result), "the policy is not loaded") {
		t.Fatalf("unanswered review did not fail closed: %s, calls = %d", textContent(result), pluginCalls.Load())
	}

	got := discover(t, clientSession, "prod")
	if len(got.Tools) != 0 || len(got.SkippedByRBAC) != 0 {
		t.Fatalf("tools = %v, skipped by RBAC = %v", got.Tools, got.SkippedByRBAC)
	}
	if len(got.SkippedUnanswered) != 1 || got.SkippedUnanswered[0] != "search: Unavailable: the policy is not loaded" {
		t.Fatalf("skipped unanswered = %v", got.SkippedUnanswered)
	}
}

// Plugins are reviewed in requests of at most maxReviewItems items, each a
// usePlugin item naming the cluster and the plugin.
func TestReviewPluginUseChunks(t *testing.T) {
	var sizes []int
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/self-access-reviews" {
			http.NotFound(w, r)
			return
		}
		var request reviewRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		sizes = append(sizes, len(request.Items))
		answers := make([]string, 0, len(request.Items))
		for _, item := range request.Items {
			if item.Operation != "usePlugin" || item.Params["cluster"] != "prod" || item.Params["name"] != item.ID {
				t.Errorf("item = %+v", item)
			}
			decision := "denied"
			if strings.HasSuffix(item.ID, "0") {
				decision = "allowed"
			}
			answers = append(answers, `{"id":"`+item.ID+`","decision":"`+decision+`"}`)
		}
		_, _ = io.WriteString(w, `{"items":[`+strings.Join(answers, ",")+`]}`)
	}))
	defer api.Close()

	client, err := openeverest.NewClient(config.Config{OpenEverestURL: api.URL, Token: "token", RequestTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	plugins := make([]string, 0, 300)
	for index := range 300 {
		plugins = append(plugins, fmt.Sprintf("p%d", index))
	}
	access, err := New(nil, client, permission.Read).pluginAccess(context.Background(), "prod", plugins)
	if err != nil {
		t.Fatal(err)
	}
	if len(sizes) != 2 || sizes[0] != maxReviewItems || sizes[1] != 300-maxReviewItems {
		t.Fatalf("request sizes = %v", sizes)
	}
	if access["p10"].decision != accessAllowed || access["p299"].decision != accessDenied || len(access) != 300 {
		t.Fatalf("access = %v", access)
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

// answerReview answers a self-access review request with answer's JSON
// for each item, given its id.
func answerReview(t *testing.T, w http.ResponseWriter, r *http.Request, answer func(reviewItem) string) {
	t.Helper()
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var request reviewRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		t.Error(err)
	}
	answers := make([]string, 0, len(request.Items))
	for _, item := range request.Items {
		body := strings.TrimPrefix(answer(item), "{")
		answers = append(answers, `{"id":"`+item.ID+`",`+body)
	}
	_, _ = io.WriteString(w, `{"items":[`+strings.Join(answers, ",")+`]}`)
}

func discover(t *testing.T, clientSession *mcp.ClientSession, cluster string) discoveryResult {
	t.Helper()
	result, err := clientSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "plugins.discover",
		Arguments: map[string]any{"cluster": cluster},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("discovery failed: %s", textContent(result))
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var got discoveryResult
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func newTestSession(t *testing.T, serverURL string, ceiling permission.Level) (*mcp.ServerSession, *mcp.ClientSession) {
	t.Helper()
	client, err := openeverest.NewClient(config.Config{
		OpenEverestURL: serverURL,
		Token:          "token",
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

func TestManifestRejectsUnknownVersion(t *testing.T) {
	for _, version := range []string{"", "v1", "v1beta1"} {
		manifest := Manifest{Version: version}
		err := manifest.Validate()
		if err == nil {
			t.Fatalf("manifest version %q was accepted", version)
		}
		for _, want := range []string{
			fmt.Sprintf("unsupported plugin MCP manifest version %q", version),
			`accepts only "v1alpha1"`,
			"experimental",
			"may change after OpenEverest 2.0.0",
			`may accept "v1" alongside it`,
		} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("version %q: error %q does not contain %q", version, err, want)
			}
		}
	}
}
