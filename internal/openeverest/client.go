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
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/openeverest/mcp-server/internal/config"
)

const maxResponseSize = 4 * 1024 * 1024

type Client struct {
	http        *http.Client
	apiBase     *url.URL
	credentials credentialProvider
}

func NewClient(cfg config.Config) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	apiBase, err := url.Parse(strings.TrimRight(cfg.OpenEverestURL, "/"))
	if err != nil {
		return nil, fmt.Errorf("parse OPENEVEREST_URL: %w", err)
	}
	if !strings.HasSuffix(strings.TrimRight(apiBase.Path, "/"), "/v1") {
		apiBase.Path = strings.TrimRight(apiBase.Path, "/") + "/v1"
	}
	requestTimeout := cfg.RequestTimeout
	if requestTimeout == 0 {
		requestTimeout = 30 * time.Second
	}
	httpClient := &http.Client{Timeout: requestTimeout}
	return &Client{
		http:        httpClient,
		apiBase:     apiBase,
		credentials: newCredentialProvider(httpClient, endpoint(apiBase, "/auth/token"), cfg),
	}, nil
}

func (c *Client) Get(ctx context.Context, path string, query url.Values) (any, error) {
	data, err := c.get(ctx, path, query)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.UseNumber()
	var result any
	if err := decoder.Decode(&result); err != nil {
		return nil, fmt.Errorf("decode OpenEverest response: %w", err)
	}
	return result, nil
}

func (c *Client) get(ctx context.Context, path string, query url.Values) ([]byte, error) {
	data, status, err := c.doGET(ctx, path, query)
	if err == nil || status != http.StatusUnauthorized || !c.credentials.Invalidate() {
		return data, err
	}
	data, _, err = c.doGET(ctx, path, query)
	return data, err
}

func (c *Client) doGET(ctx context.Context, path string, query url.Values) ([]byte, int, error) {
	token, err := c.credentials.Bearer(ctx)
	if err != nil {
		return nil, 0, err
	}
	target := endpoint(c.apiBase, path)
	parsed, err := url.Parse(target)
	if err != nil {
		return nil, 0, fmt.Errorf("build OpenEverest request URL: %w", err)
	}
	parsed.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, 0, fmt.Errorf("create OpenEverest request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	response, err := c.http.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("OpenEverest request failed: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponseSize+1))
	if err != nil {
		return nil, response.StatusCode, fmt.Errorf("read OpenEverest response: %w", err)
	}
	if len(data) > maxResponseSize {
		return nil, response.StatusCode, fmt.Errorf("OpenEverest response exceeded %d bytes", maxResponseSize)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, response.StatusCode, fmt.Errorf(
			"OpenEverest request failed with status %d%s",
			response.StatusCode,
			errorMessage(data),
		)
	}
	return data, response.StatusCode, nil
}

func endpoint(base *url.URL, path string) string {
	result := *base
	result.RawPath = strings.TrimRight(base.EscapedPath(), "/") + "/" + strings.TrimLeft(path, "/")
	result.Path, _ = url.PathUnescape(result.RawPath)
	return result.String()
}

func errorMessage(data []byte) string {
	var response struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(data, &response) == nil && response.Message != "" {
		return ": " + strings.TrimSpace(response.Message)
	}
	return ""
}
