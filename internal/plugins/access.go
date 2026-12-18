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
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/openeverest/mcp-server/internal/openeverest"
)

// maxReviewItems is the most items OpenEverest answers in one self-access
// review request.
const maxReviewItems = 256

type accessDecision int

const (
	accessAllowed accessDecision = iota
	accessDenied
	// accessUnknown is an item OpenEverest could not answer. The plugin is
	// skipped, as when denied, but the reason is reported.
	accessUnknown
)

type pluginAccess struct {
	decision accessDecision
	reason   string
}

type reviewItem struct {
	ID        string            `json:"id"`
	Operation string            `json:"operation"`
	Params    map[string]string `json:"params"`
}

type reviewRequest struct {
	Items []reviewItem `json:"items"`
}

type reviewError struct {
	Reason  string `json:"reason"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

type reviewAnswer struct {
	ID       string       `json:"id"`
	Decision string       `json:"decision,omitempty"`
	Error    *reviewError `json:"error,omitempty"`
}

type reviewResponse struct {
	Items []reviewAnswer `json:"items"`
}

// errLegacyPermissions means OpenEverest cannot answer usePlugin reviews,
// such as a release before self-access reviews: the caller checks
// GET /permissions instead.
var errLegacyPermissions = errors.New("self-access reviews are not available")

// pluginAccess asks OpenEverest whether the caller may use each plugin in
// cluster, with one usePlugin review item per plugin. An OpenEverest without
// self-access reviews is asked GET /permissions instead.
func (r *Registry) pluginAccess(ctx context.Context, cluster string, plugins []string) (map[string]pluginAccess, error) {
	access, err := r.reviewPluginUse(ctx, cluster, plugins)
	if !errors.Is(err, errLegacyPermissions) {
		return access, err
	}
	permissions, err := r.permissions(ctx)
	if err != nil {
		return nil, err
	}
	access = make(map[string]pluginAccess, len(plugins))
	for _, plugin := range plugins {
		if allowsPlugin(permissions, cluster, plugin) {
			access[plugin] = pluginAccess{decision: accessAllowed}
		} else {
			access[plugin] = pluginAccess{decision: accessDenied}
		}
	}
	return access, nil
}

func (r *Registry) reviewPluginUse(ctx context.Context, cluster string, plugins []string) (map[string]pluginAccess, error) {
	access := make(map[string]pluginAccess, len(plugins))
	for start := 0; start < len(plugins); start += maxReviewItems {
		chunk := plugins[start:min(start+maxReviewItems, len(plugins))]
		items := make([]reviewItem, 0, len(chunk))
		for _, plugin := range chunk {
			items = append(items, reviewItem{
				ID:        plugin,
				Operation: "usePlugin",
				Params:    map[string]string{"cluster": cluster, "name": plugin},
			})
		}
		answers, err := r.review(ctx, items)
		if err != nil {
			return nil, err
		}
		for _, plugin := range chunk {
			answer, ok := answers[plugin]
			if !ok {
				access[plugin] = pluginAccess{decision: accessUnknown, reason: "OpenEverest returned no answer"}
				continue
			}
			if unknownOperation(answer) {
				return nil, errLegacyPermissions
			}
			access[plugin] = answerAccess(answer)
		}
	}
	return access, nil
}

func (r *Registry) review(ctx context.Context, items []reviewItem) (map[string]reviewAnswer, error) {
	value, err := r.client.Request(ctx, http.MethodPost, "/self-access-reviews", nil, reviewRequest{Items: items})
	if err != nil {
		var apiError *openeverest.APIError
		if errors.As(err, &apiError) && apiError.StatusCode == http.StatusNotFound {
			return nil, errLegacyPermissions
		}
		return nil, fmt.Errorf("review plugin access: %w", err)
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode self-access review: %w", err)
	}
	var response reviewResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("decode self-access review: %w", err)
	}
	answers := make(map[string]reviewAnswer, len(response.Items))
	for _, answer := range response.Items {
		answers[answer.ID] = answer
	}
	return answers, nil
}

// unknownOperation reports an OpenEverest that does not know usePlugin:
// newer releases answer NotImplemented, older ones InvalidRequest.
func unknownOperation(answer reviewAnswer) bool {
	return answer.Decision == "error" && answer.Error != nil && answer.Error.Field == "operation" &&
		(answer.Error.Reason == "NotImplemented" || answer.Error.Reason == "InvalidRequest")
}

func answerAccess(answer reviewAnswer) pluginAccess {
	switch answer.Decision {
	case "allowed":
		return pluginAccess{decision: accessAllowed}
	case "denied":
		return pluginAccess{decision: accessDenied}
	case "error":
		if answer.Error != nil {
			return pluginAccess{decision: accessUnknown, reason: answer.Error.Reason + ": " + answer.Error.Message}
		}
		return pluginAccess{decision: accessUnknown, reason: "OpenEverest could not answer"}
	default:
		return pluginAccess{decision: accessUnknown, reason: fmt.Sprintf("unexpected decision %q", answer.Decision)}
	}
}

type userPermissions struct {
	Enabled     bool       `json:"enabled"`
	Permissions [][]string `json:"permissions,omitempty"`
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

// allowsPlugin matches the grants GET /permissions lists the way an
// OpenEverest without self-access reviews checks plugin use: use on
// plugin/<name>, or any action on the plugin.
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
