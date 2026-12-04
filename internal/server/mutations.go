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
	"net/http"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/openeverest/mcp-server/internal/openeverest"
	"github.com/openeverest/mcp-server/internal/permission"
)

type objectCreateArgs struct {
	Cluster   string         `json:"cluster" jsonschema:"OpenEverest cluster name"`
	Namespace string         `json:"namespace" jsonschema:"Managed namespace"`
	Body      map[string]any `json:"body" jsonschema:"OpenEverest resource document"`
	DryRun    bool           `json:"dryRun,omitempty" jsonschema:"Validate without persisting when the endpoint supports it"`
}

type objectUpdateArgs struct {
	Cluster   string         `json:"cluster" jsonschema:"OpenEverest cluster name"`
	Namespace string         `json:"namespace" jsonschema:"Managed namespace"`
	Name      string         `json:"name" jsonschema:"Resource name"`
	Body      map[string]any `json:"body" jsonschema:"Complete OpenEverest resource document"`
	DryRun    bool           `json:"dryRun,omitempty" jsonschema:"Validate without persisting when the endpoint supports it"`
}

type objectDeleteArgs struct {
	Cluster   string `json:"cluster" jsonschema:"OpenEverest cluster name"`
	Namespace string `json:"namespace" jsonschema:"Managed namespace"`
	Name      string `json:"name" jsonschema:"Resource name"`
	DryRun    bool   `json:"dryRun,omitempty" jsonschema:"Validate without deleting when the endpoint supports it"`
}

type instanceDeleteArgs struct {
	objectDeleteArgs
	DeletionPolicy string `json:"deletionPolicy,omitempty" jsonschema:"Optional instance deletion policy (Cascade or Orphan)"`
}

type backupDeleteArgs struct {
	objectDeleteArgs
	DeletionPolicy string `json:"deletionPolicy,omitempty" jsonschema:"Optional backup deletion policy (Delete or Retain)"`
}

func addMutationTools(server *mcp.Server, client *openeverest.Client, ceiling permission.Level) {
	addWriteTool(server, ceiling, permission.Operate, "lifecycle", "instances.create",
		"Create a database instance", false, false,
		func(ctx context.Context, in objectCreateArgs) (any, error) {
			return client.Request(ctx, http.MethodPost, namespacePath(in.Cluster, in.Namespace, "instances"), dryRunQuery(in.DryRun), in.Body)
		})
	addWriteTool(server, ceiling, permission.Operate, "lifecycle", "instances.update",
		"Replace a database instance", false, true,
		func(ctx context.Context, in objectUpdateArgs) (any, error) {
			return client.Request(ctx, http.MethodPut, namespaceResourcePath(in.Cluster, in.Namespace, "instances", in.Name), dryRunQuery(in.DryRun), in.Body)
		})
	addWriteTool(server, ceiling, permission.Operate, "backup", "backups.create",
		"Create a database backup", false, false,
		func(ctx context.Context, in objectCreateArgs) (any, error) {
			return client.Request(ctx, http.MethodPost, namespacePath(in.Cluster, in.Namespace, "backups"), nil, in.Body)
		})
	addWriteTool(server, ceiling, permission.Restore, "restore", "restores.create",
		"Restore a database from a backup", true, false,
		func(ctx context.Context, in objectCreateArgs) (any, error) {
			return client.Request(ctx, http.MethodPost, namespacePath(in.Cluster, in.Namespace, "restores"), nil, in.Body)
		})

	addWriteTool(server, ceiling, permission.Configuration, "configuration", "backup_storages.create",
		"Create a backup storage", false, false,
		func(ctx context.Context, in objectCreateArgs) (any, error) {
			return client.Request(ctx, http.MethodPost, namespacePath(in.Cluster, in.Namespace, "backup-storages"), dryRunQuery(in.DryRun), in.Body)
		})
	addWriteTool(server, ceiling, permission.Configuration, "configuration", "backup_storages.update",
		"Replace a backup storage", false, true,
		func(ctx context.Context, in objectUpdateArgs) (any, error) {
			return client.Request(ctx, http.MethodPut, namespaceResourcePath(in.Cluster, in.Namespace, "backup-storages", in.Name), dryRunQuery(in.DryRun), in.Body)
		})
	addWriteTool(server, ceiling, permission.Configuration, "configuration", "monitoring_destinations.create",
		"Create a monitoring destination", false, false,
		func(ctx context.Context, in objectCreateArgs) (any, error) {
			return client.Request(ctx, http.MethodPost, namespacePath(in.Cluster, in.Namespace, "monitoring-destinations"), dryRunQuery(in.DryRun), in.Body)
		})
	addWriteTool(server, ceiling, permission.Configuration, "configuration", "monitoring_destinations.update",
		"Replace a monitoring destination", false, true,
		func(ctx context.Context, in objectUpdateArgs) (any, error) {
			return client.Request(ctx, http.MethodPut, namespaceResourcePath(in.Cluster, in.Namespace, "monitoring-destinations", in.Name), dryRunQuery(in.DryRun), in.Body)
		})

	addWriteTool(server, ceiling, permission.Destructive, "destructive", "instances.delete",
		"Delete a database instance", true, true,
		func(ctx context.Context, in instanceDeleteArgs) (any, error) {
			query := dryRunQuery(in.DryRun)
			if in.DeletionPolicy != "" {
				query.Set("deletionPolicy", in.DeletionPolicy)
			}
			return client.Request(ctx, http.MethodDelete, namespaceResourcePath(in.Cluster, in.Namespace, "instances", in.Name), query, nil)
		})
	addWriteTool(server, ceiling, permission.Destructive, "destructive", "backups.delete",
		"Delete a backup", true, true,
		func(ctx context.Context, in backupDeleteArgs) (any, error) {
			query := url.Values{}
			if in.DeletionPolicy != "" {
				query.Set("deletionPolicy", in.DeletionPolicy)
			}
			return client.Request(ctx, http.MethodDelete, namespaceResourcePath(in.Cluster, in.Namespace, "backups", in.Name), query, nil)
		})
	addWriteTool(server, ceiling, permission.Destructive, "destructive", "restores.delete",
		"Delete a restore resource", true, true,
		func(ctx context.Context, in objectDeleteArgs) (any, error) {
			return client.Request(ctx, http.MethodDelete, namespaceResourcePath(in.Cluster, in.Namespace, "restores", in.Name), nil, nil)
		})
	addWriteTool(server, ceiling, permission.Destructive, "destructive", "backup_storages.delete",
		"Delete a backup storage", true, true,
		func(ctx context.Context, in objectDeleteArgs) (any, error) {
			return client.Request(ctx, http.MethodDelete, namespaceResourcePath(in.Cluster, in.Namespace, "backup-storages", in.Name), dryRunQuery(in.DryRun), nil)
		})
	addWriteTool(server, ceiling, permission.Destructive, "destructive", "monitoring_destinations.delete",
		"Delete a monitoring destination", true, true,
		func(ctx context.Context, in objectDeleteArgs) (any, error) {
			return client.Request(ctx, http.MethodDelete, namespaceResourcePath(in.Cluster, in.Namespace, "monitoring-destinations", in.Name), dryRunQuery(in.DryRun), nil)
		})
}

func addWriteTool[In any](
	server *mcp.Server,
	ceiling permission.Level,
	required permission.Level,
	group, name, description string,
	destructive, idempotent bool,
	handler func(context.Context, In) (any, error),
) {
	if !ceiling.Allows(required) {
		return
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        name,
		Description: description,
		Meta: mcp.Meta{
			"openeverest.toolGroup":  group,
			"openeverest.permission": required.String(),
		},
		Annotations: &mcp.ToolAnnotations{
			Title:           strings.ReplaceAll(name, ".", " "),
			DestructiveHint: &destructive,
			IdempotentHint:  idempotent,
		},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		result, err := handler(ctx, in)
		return nil, result, err
	})
}

func namespacePath(cluster, namespace, resource string) string {
	return "/clusters/" + url.PathEscape(cluster) + "/namespaces/" + url.PathEscape(namespace) + "/" + resource
}

func namespaceResourcePath(cluster, namespace, resource, name string) string {
	return namespacePath(cluster, namespace, resource) + "/" + url.PathEscape(name)
}

func dryRunQuery(enabled bool) url.Values {
	query := url.Values{}
	if enabled {
		query.Set("dryRun", "All")
	}
	return query
}
