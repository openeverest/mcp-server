// Copyright (C) 2026 The OpenEverest Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package openeverest

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openeverest/mcp-server/internal/config"
)

func TestClientUsesAccessTokenAndDecodesResponse(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer initial" {
			t.Errorf("Authorization = %q", got)
		}
		if r.URL.Path != "/v1/clusters" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[{"name":"prod"}]}`)
	}))
	defer api.Close()

	client := newTestClient(t, api.URL, config.Config{
		AccessToken: "initial",
	})
	result, err := client.Get(context.Background(), "/clusters", nil)
	if err != nil {
		t.Fatal(err)
	}
	data, ok := result.(map[string]any)
	if !ok || len(data["items"].([]any)) != 1 {
		t.Fatalf("result = %#v", result)
	}
}

func TestClientReplaysMutationBodyAfterTokenRefresh(t *testing.T) {
	var requests atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/auth/token":
			_, _ = io.WriteString(w, `{"access_token":"refreshed","expires_in":900,"refresh_token":"refresh-2"}`)
		case "/v1/clusters/prod/namespaces/demo/instances":
			requests.Add(1)
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["kind"] != "Instance" {
				t.Errorf("body = %#v", body)
			}
			if r.Header.Get("Authorization") == "Bearer stale" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = io.WriteString(w, `{"metadata":{"name":"db-1"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	client := newTestClient(t, api.URL, config.Config{
		AccessToken:  "stale",
		RefreshToken: "refresh-1",
	})
	_, err := client.Request(context.Background(), http.MethodPost,
		"/clusters/prod/namespaces/demo/instances", nil, map[string]any{"kind": "Instance"})
	if err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 2 {
		t.Fatalf("mutation requests = %d, want 2", requests.Load())
	}
}

func TestClientRefreshesAfterUnauthorized(t *testing.T) {
	var requests atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/auth/token":
			var request tokenRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Fatal(err)
			}
			if request.GrantType != "refresh_token" || request.RefreshToken != "refresh-1" {
				t.Errorf("token request = %#v", request)
			}
			_, _ = io.WriteString(w, `{"access_token":"refreshed","expires_in":900,"refresh_token":"refresh-2","token_type":"Bearer"}`)
		case "/v1/clusters":
			requests.Add(1)
			if r.Header.Get("Authorization") == "Bearer stale" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"message":"expired"}`)
				return
			}
			_, _ = io.WriteString(w, `{"items":[]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	client := newTestClient(t, api.URL, config.Config{
		AccessToken:  "stale",
		RefreshToken: "refresh-1",
	})
	if _, err := client.Get(context.Background(), "/clusters", nil); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 2 {
		t.Fatalf("cluster requests = %d, want 2", requests.Load())
	}
}

func TestClientUsesPasswordGrant(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/auth/token" {
			http.NotFound(w, r)
			return
		}
		var request tokenRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request.GrantType != "password" || request.Username != "alice" || request.Password != "secret" {
			t.Errorf("token request = %#v", request)
		}
		_, _ = io.WriteString(w, `{"access_token":"access","expires_in":900,"refresh_token":"refresh","token_type":"Bearer"}`)
	}))
	defer api.Close()

	client := newTestClient(t, api.URL, config.Config{
		Username: "alice",
		Password: "secret",
	})
	_, err := client.credentials.Bearer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
}

func TestClientFallsBackToPasswordWhenRefreshTokenIsRejected(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/auth/token" {
			http.NotFound(w, r)
			return
		}
		var request tokenRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		switch request.GrantType {
		case "refresh_token":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"message":"expired refresh token"}`)
		case "password":
			_, _ = io.WriteString(w, `{"access_token":"access","expires_in":900,"refresh_token":"new-refresh","token_type":"Bearer"}`)
		default:
			t.Errorf("unexpected grant type %q", request.GrantType)
		}
	}))
	defer api.Close()

	client := newTestClient(t, api.URL, config.Config{
		RefreshToken: "expired",
		Username:     "alice",
		Password:     "secret",
	})
	token, err := client.credentials.Bearer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if token != "access" {
		t.Fatalf("token = %q", token)
	}
}

func TestClientDoesNotExposeResponseBodyOrTokenInErrors(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"forbidden","details":"very-secret-detail"}`)
	}))
	defer api.Close()

	client := newTestClient(t, api.URL, config.Config{AccessToken: "very-secret-token"})
	_, err := client.Get(context.Background(), "/clusters", nil)
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "very-secret-token") || strings.Contains(err.Error(), "very-secret-detail") {
		t.Fatalf("error leaked a secret: %v", err)
	}
	if !strings.Contains(err.Error(), "status 403: forbidden") {
		t.Fatalf("error = %v", err)
	}
}

func TestClientPreservesEscapedPathSegment(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/v1/clusters/a%2Fb" {
			t.Errorf("escaped path = %q", r.URL.EscapedPath())
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	defer api.Close()

	client := newTestClient(t, api.URL, config.Config{AccessToken: "token"})
	if _, err := client.Get(context.Background(), "/clusters/a%2Fb", nil); err != nil {
		t.Fatal(err)
	}
}

func newTestClient(t *testing.T, serverURL string, credentials config.Config) *Client {
	t.Helper()
	credentials.OpenEverestURL = serverURL
	credentials.RequestTimeout = time.Second
	client, err := NewClient(credentials)
	if err != nil {
		t.Fatal(err)
	}
	return client
}
