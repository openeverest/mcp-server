// Copyright (C) 2026 The OpenEverest Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/openeverest/mcp-server/internal/openeverest"
	"github.com/openeverest/mcp-server/internal/permission"
)

type Registry struct {
	client     *openeverest.Client
	server     *mcp.Server
	ceiling    permission.Level
	discoverMu sync.Mutex
	mu         sync.Mutex
	names      map[string][]string
}

type descriptor struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

type userPermissions struct {
	Enabled     bool       `json:"enabled"`
	Permissions [][]string `json:"permissions,omitempty"`
}

type discoverArgs struct {
	Cluster string `json:"cluster" jsonschema:"OpenEverest cluster whose visible plugins should be discovered"`
}

type discoveryResult struct {
	Cluster       string   `json:"cluster"`
	Plugins       []string `json:"plugins"`
	Tools         []string `json:"tools"`
	SkippedByRBAC []string `json:"skippedByRbac,omitempty"`
	SkippedAbove  []string `json:"skippedAboveCeiling,omitempty"`
}

func New(server *mcp.Server, client *openeverest.Client, ceiling permission.Level) *Registry {
	return &Registry{
		client:  client,
		server:  server,
		ceiling: ceiling,
		names:   map[string][]string{},
	}
}

func (r *Registry) AddDiscoveryTool() {
	mcp.AddTool(r.server, &mcp.Tool{
		Name:        "plugins.discover",
		Description: "Discover MCP tools from enabled OpenEverest plugins in a cluster",
		Annotations: &mcp.ToolAnnotations{
			Title:        "plugins discover",
			ReadOnlyHint: true,
		},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in discoverArgs) (*mcp.CallToolResult, any, error) {
		result, err := r.Discover(ctx, in.Cluster)
		return nil, result, err
	})
}

func (r *Registry) Discover(ctx context.Context, cluster string) (discoveryResult, error) {
	r.discoverMu.Lock()
	defer r.discoverMu.Unlock()
	if cluster == "" || !namePattern.MatchString(cluster) {
		return discoveryResult{}, fmt.Errorf("invalid cluster name %q", cluster)
	}
	r.removeCluster(cluster)

	descriptors, err := r.listPlugins(ctx, cluster)
	if err != nil {
		return discoveryResult{}, err
	}
	permissions, err := r.permissions(ctx)
	if err != nil {
		return discoveryResult{}, err
	}

	names := make([]string, 0)
	skippedByRBAC := make([]string, 0)
	skippedAbove := make([]string, 0)
	pluginNames := make([]string, 0, len(descriptors))
	registrations := make([]func(), 0)
	for _, descriptor := range descriptors {
		if !namePattern.MatchString(descriptor.Name) {
			return discoveryResult{}, fmt.Errorf("plugin returned invalid name %q", descriptor.Name)
		}
		pluginNames = append(pluginNames, descriptor.Name)
		if !allowsPlugin(permissions, cluster, descriptor.Name) {
			skippedByRBAC = append(skippedByRBAC, descriptor.Name)
			continue
		}
		manifest, err := r.manifest(ctx, cluster, descriptor.Name)
		if err != nil {
			var apiError *openeverest.APIError
			if errors.As(err, &apiError) && apiError.StatusCode == http.StatusNotFound {
				continue
			}
			return discoveryResult{}, fmt.Errorf("discover plugin %q: %w", descriptor.Name, err)
		}
		if err := manifest.Validate(); err != nil {
			return discoveryResult{}, fmt.Errorf("discover plugin %q: %w", descriptor.Name, err)
		}
		for index := range manifest.Tools {
			operation := manifest.Tools[index]
			if !r.ceiling.Allows(operation.required) {
				skippedAbove = append(skippedAbove, descriptor.Name+"."+operation.Name)
				continue
			}
			name := dynamicToolName(cluster, descriptor.Name, operation.Name)
			if !namePattern.MatchString(name) {
				return discoveryResult{}, fmt.Errorf("plugin tool has invalid MCP name %q", name)
			}
			names = append(names, name)
			operationCopy := operation
			registrations = append(registrations, func() {
				r.addTool(cluster, descriptor.Name, name, operationCopy)
			})
		}
	}

	for _, register := range registrations {
		register()
	}
	r.mu.Lock()
	r.names[cluster] = append([]string(nil), names...)
	r.mu.Unlock()
	sort.Strings(pluginNames)
	sort.Strings(names)
	sort.Strings(skippedByRBAC)
	sort.Strings(skippedAbove)
	return discoveryResult{
		Cluster:       cluster,
		Plugins:       pluginNames,
		Tools:         names,
		SkippedByRBAC: skippedByRBAC,
		SkippedAbove:  skippedAbove,
	}, nil
}

func (r *Registry) listPlugins(ctx context.Context, cluster string) ([]descriptor, error) {
	value, err := r.client.Get(ctx, "/clusters/"+url.PathEscape(cluster)+"/plugins", nil)
	if err != nil {
		return nil, err
	}
	var result []descriptor
	data, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode plugin list: %w", err)
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("decode plugin list: %w", err)
	}
	return result, nil
}

func (r *Registry) permissions(ctx context.Context) (userPermissions, error) {
	value, err := r.client.Get(ctx, "/permissions", nil)
	if err != nil {
		return userPermissions{}, err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return userPermissions{}, fmt.Errorf("encode user permissions: %w", err)
	}
	var result userPermissions
	if err := json.Unmarshal(data, &result); err != nil {
		return userPermissions{}, fmt.Errorf("decode user permissions: %w", err)
	}
	return result, nil
}

func (r *Registry) manifest(ctx context.Context, cluster, plugin string) (*Manifest, error) {
	value, err := r.client.Get(ctx,
		"/clusters/"+url.PathEscape(cluster)+"/plugins/"+url.PathEscape(plugin)+ManifestPath,
		nil,
	)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode plugin manifest: %w", err)
	}
	var result Manifest
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("decode plugin manifest: %w", err)
	}
	return &result, nil
}

func (r *Registry) addTool(cluster, plugin, toolName string, operation Operation) {
	destructive := operation.Destructive
	r.server.AddTool(&mcp.Tool{
		Name:        toolName,
		Description: operation.Description,
		InputSchema: operation.InputSchema,
		Meta: mcp.Meta{
			"openeverest.plugin":     plugin,
			"openeverest.cluster":    cluster,
			"openeverest.permission": operation.required.String(),
		},
		Annotations: &mcp.ToolAnnotations{
			Title:           strings.ReplaceAll(operation.Name, ".", " "),
			ReadOnlyHint:    operation.required == permission.Read,
			DestructiveHint: &destructive,
			IdempotentHint:  operation.Idempotent,
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		result := &mcp.CallToolResult{}
		if err := r.authorizePlugin(ctx, cluster, plugin); err != nil {
			result.SetError(err)
			return result, nil
		}
		arguments, err := decodeArguments(req.Params.Arguments, operation)
		if err != nil {
			result.SetError(err)
			return result, nil
		}
		path, query, body, err := operationRequest(operation, arguments)
		if err != nil {
			result.SetError(err)
			return result, nil
		}
		response, err := r.client.Request(
			ctx,
			operation.Method,
			"/clusters/"+url.PathEscape(cluster)+"/plugins/"+url.PathEscape(plugin)+path,
			query,
			body,
		)
		if err != nil {
			result.SetError(err)
			return result, nil
		}
		data, err := json.Marshal(response)
		if err != nil {
			result.SetError(fmt.Errorf("encode plugin response: %w", err))
			return result, nil
		}
		result.Content = []mcp.Content{&mcp.TextContent{Text: string(data)}}
		result.StructuredContent = response
		return result, nil
	})
}

func (r *Registry) authorizePlugin(ctx context.Context, cluster, plugin string) error {
	plugins, err := r.listPlugins(ctx, cluster)
	if err != nil {
		return err
	}
	visible := false
	for _, candidate := range plugins {
		if candidate.Name == plugin {
			visible = true
			break
		}
	}
	if !visible {
		return fmt.Errorf("plugin %q is no longer available in cluster %q", plugin, cluster)
	}
	permissions, err := r.permissions(ctx)
	if err != nil {
		return err
	}
	if !allowsPlugin(permissions, cluster, plugin) {
		return fmt.Errorf("OpenEverest denied use of plugin %q", plugin)
	}
	return nil
}

func decodeArguments(raw json.RawMessage, operation Operation) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	var arguments any
	if err := decoder.Decode(&arguments); err != nil {
		return nil, fmt.Errorf("decode tool arguments: %w", err)
	}
	if err := operation.resolved.Validate(arguments); err != nil {
		return nil, fmt.Errorf("invalid tool arguments: %w", err)
	}
	result, ok := arguments.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("plugin tool arguments must be an object")
	}
	return result, nil
}

func operationRequest(operation Operation, arguments map[string]any) (string, url.Values, any, error) {
	path := operation.Path
	for _, name := range operation.PathParams {
		value, exists := arguments[name]
		if !exists {
			return "", nil, nil, fmt.Errorf("path parameter %q is missing", name)
		}
		path = strings.ReplaceAll(path, "{"+name+"}", url.PathEscape(fmt.Sprint(value)))
	}
	query := url.Values{}
	for _, name := range operation.QueryParams {
		value, exists := arguments[name]
		if exists && value != nil {
			query.Set(name, fmt.Sprint(value))
		}
	}
	var body any
	if operation.BodyField != "" {
		var exists bool
		body, exists = arguments[operation.BodyField]
		if !exists {
			return "", nil, nil, fmt.Errorf("body field %q is missing", operation.BodyField)
		}
	}
	return path, query, body, nil
}

func allowsPlugin(permissions userPermissions, cluster, plugin string) bool {
	if !permissions.Enabled {
		return true
	}
	for _, policy := range permissions.Permissions {
		if len(policy) != 4 {
			continue
		}
		resource, action, object := policy[1], policy[2], policy[3]
		direct := wildcardMatch(resource, "plugin/"+plugin) &&
			wildcardMatch(action, "use") &&
			wildcardMatch(object, "*")
		admin := wildcardMatch(resource, "plugins") &&
			wildcardMatch(action, "*") &&
			wildcardMatch(object, cluster+"/"+plugin)
		if direct || admin {
			return true
		}
	}
	return false
}

func wildcardMatch(pattern, value string) bool {
	parts := strings.Split(pattern, "*")
	for index := range parts {
		parts[index] = regexp.QuoteMeta(parts[index])
	}
	expression := "^" + strings.Join(parts, ".*") + "$"
	return regexp.MustCompile(expression).MatchString(value)
}

func (r *Registry) removeCluster(cluster string) {
	r.mu.Lock()
	names := append([]string(nil), r.names[cluster]...)
	delete(r.names, cluster)
	r.mu.Unlock()
	r.server.RemoveTools(names...)
}

func dynamicToolName(cluster, plugin, operation string) string {
	return "plugin." + cluster + "." + plugin + "." + operation
}
