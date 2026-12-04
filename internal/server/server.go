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
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/openeverest/mcp-server/internal/openeverest"
	"github.com/openeverest/mcp-server/internal/permission"
	"github.com/openeverest/mcp-server/internal/plugins"
)

const Version = "0.1.0-dev"

type clusterArgs struct {
	Cluster string `json:"cluster" jsonschema:"OpenEverest cluster name"`
}

type namedResourceArgs struct {
	Cluster string `json:"cluster" jsonschema:"OpenEverest cluster name"`
	Name    string `json:"name" jsonschema:"Resource name"`
}

type namespaceArgs struct {
	Cluster   string `json:"cluster" jsonschema:"OpenEverest cluster name"`
	Namespace string `json:"namespace" jsonschema:"Managed namespace"`
}

type instanceArgs struct {
	Cluster   string `json:"cluster" jsonschema:"OpenEverest cluster name"`
	Namespace string `json:"namespace" jsonschema:"Managed namespace"`
	Name      string `json:"name" jsonschema:"Instance name"`
}

type eventArgs struct {
	Cluster    string `json:"cluster" jsonschema:"OpenEverest cluster name"`
	Namespaces string `json:"namespaces,omitempty" jsonschema:"Optional comma-separated namespaces"`
	Kinds      string `json:"kinds,omitempty" jsonschema:"Optional comma-separated object kinds"`
	Reasons    string `json:"reasons,omitempty" jsonschema:"Optional comma-separated event reasons"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum events to return (1-1000)"`
	Continue   string `json:"continue,omitempty" jsonschema:"Opaque continuation token from a previous page"`
}

type Option func(*options)

type options struct {
	permission permission.Level
}

func WithPermissionCeiling(level permission.Level) Option {
	return func(options *options) {
		options.permission = level
	}
}

func New(client *openeverest.Client, opts ...Option) *mcp.Server {
	options := options{permission: permission.Read}
	for _, option := range opts {
		option(&options)
	}
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "openeverest",
		Version: Version,
	}, nil)
	addTool(server, "clusters.list", "List OpenEverest clusters", func(ctx context.Context, _ struct{}) (any, error) {
		return client.Get(ctx, "/clusters", nil)
	})
	addTool(server, "clusters.get", "Get an OpenEverest cluster", func(ctx context.Context, in clusterArgs) (any, error) {
		return client.Get(ctx, "/clusters/"+url.PathEscape(in.Cluster), nil)
	})
	addTool(server, "namespaces.list", "List managed namespaces in a cluster", func(ctx context.Context, in clusterArgs) (any, error) {
		return client.Get(ctx, "/clusters/"+url.PathEscape(in.Cluster)+"/namespaces", nil)
	})
	addTool(server, "providers.list", "List database providers in a cluster", func(ctx context.Context, in clusterArgs) (any, error) {
		return client.Get(ctx, "/clusters/"+url.PathEscape(in.Cluster)+"/providers", nil)
	})
	addTool(server, "providers.get", "Get a database provider", func(ctx context.Context, in namedResourceArgs) (any, error) {
		return client.Get(ctx, "/clusters/"+url.PathEscape(in.Cluster)+"/providers/"+url.PathEscape(in.Name), nil)
	})
	addTool(server, "instances.list", "List database instances in a managed namespace", func(ctx context.Context, in namespaceArgs) (any, error) {
		return client.Get(ctx,
			"/clusters/"+url.PathEscape(in.Cluster)+"/namespaces/"+url.PathEscape(in.Namespace)+"/instances",
			nil,
		)
	})
	addTool(server, "instances.get", "Get a database instance", func(ctx context.Context, in instanceArgs) (any, error) {
		return client.Get(ctx,
			"/clusters/"+url.PathEscape(in.Cluster)+"/namespaces/"+url.PathEscape(in.Namespace)+"/instances/"+url.PathEscape(in.Name),
			nil,
		)
	})
	addTool(server, "events.list", "List lifecycle events visible to the current user", func(ctx context.Context, in eventArgs) (any, error) {
		if in.Limit < 0 || in.Limit > 1000 {
			return nil, fmt.Errorf("limit must be between 1 and 1000")
		}
		query := url.Values{}
		setQuery(query, "namespaces", in.Namespaces)
		setQuery(query, "kinds", in.Kinds)
		setQuery(query, "reasons", in.Reasons)
		setQuery(query, "continue", in.Continue)
		if in.Limit != 0 {
			query.Set("limit", strconv.Itoa(in.Limit))
		}
		return client.Get(ctx, "/clusters/"+url.PathEscape(in.Cluster)+"/events", query)
	})
	addMutationTools(server, client, options.permission)
	plugins.New(server, client, options.permission).AddDiscoveryTool()
	return server
}

func addTool[In any](server *mcp.Server, name, description string, handler func(context.Context, In) (any, error)) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        name,
		Description: description,
		Annotations: &mcp.ToolAnnotations{
			Title:        strings.ReplaceAll(name, ".", " "),
			ReadOnlyHint: true,
		},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		result, err := handler(ctx, in)
		return nil, result, err
	})
}

func setQuery(query url.Values, key, value string) {
	if value != "" {
		query.Set(key, value)
	}
}
