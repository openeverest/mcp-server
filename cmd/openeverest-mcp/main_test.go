// Copyright (C) 2026 The OpenEverest Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestStdioTransport(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/clusters" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"items":[]}`)
	}))
	defer api.Close()

	command := exec.Command(os.Args[0], "-test.run=TestStdioHelperProcess")
	command.Env = append(os.Environ(),
		"GO_WANT_STDIO_HELPER=1",
		"OPENEVEREST_URL="+api.URL,
		"OPENEVEREST_ACCESS_TOKEN=token",
	)
	client := mcp.NewClient(&mcp.Implementation{Name: "stdio-test", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.CommandTransport{Command: command}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 8 {
		t.Fatalf("tool count = %d, want 8", len(tools.Tools))
	}
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "clusters.list",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("tool call failed: %#v", result.Content)
	}
}

func TestStdioHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_STDIO_HELPER") != "1" {
		return
	}
	if err := run(context.Background()); err != nil {
		t.Fatal(err)
	}
	os.Exit(0)
}
