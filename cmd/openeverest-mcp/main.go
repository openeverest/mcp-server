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
	"fmt"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/openeverest/mcp-server/internal/config"
	"github.com/openeverest/mcp-server/internal/openeverest"
	"github.com/openeverest/mcp-server/internal/server"
)

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "openeverest-mcp: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg, err := config.FromEnv(os.Getenv)
	if err != nil {
		return err
	}
	client, err := openeverest.NewClient(cfg)
	if err != nil {
		return err
	}
	return server.New(client, server.WithPermissionCeiling(cfg.Permission)).Run(ctx, &mcp.StdioTransport{})
}
