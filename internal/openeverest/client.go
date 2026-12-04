// Copyright (C) 2026 The OpenEverest Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package openeverest

import (
	"bytes"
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
const maxRequestSize = 1024 * 1024

type Client struct {
	http        *http.Client
	apiBase     *url.URL
	credentials credentialProvider
}

type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string {
	return e.Message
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
	return c.Request(ctx, http.MethodGet, path, query, nil)
}

func (c *Client) Request(ctx context.Context, method, path string, query url.Values, body any) (any, error) {
	var requestBody []byte
	var err error
	if body != nil {
		requestBody, err = json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encode OpenEverest request: %w", err)
		}
		if len(requestBody) > maxRequestSize {
			return nil, fmt.Errorf("OpenEverest request exceeded %d bytes", maxRequestSize)
		}
	}
	data, err := c.request(ctx, method, path, query, requestBody)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var result any
	if err := decoder.Decode(&result); err != nil {
		return nil, fmt.Errorf("decode OpenEverest response: %w", err)
	}
	return result, nil
}

func (c *Client) request(ctx context.Context, method, path string, query url.Values, body []byte) ([]byte, error) {
	data, status, err := c.doRequest(ctx, method, path, query, body)
	if err == nil || status != http.StatusUnauthorized || !c.credentials.Invalidate() {
		return data, err
	}
	data, _, err = c.doRequest(ctx, method, path, query, body)
	return data, err
}

func (c *Client) doRequest(ctx context.Context, method, path string, query url.Values, body []byte) ([]byte, int, error) {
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

	req, err := http.NewRequestWithContext(ctx, method, parsed.String(), bytes.NewReader(body))
	if err != nil {
		return nil, 0, fmt.Errorf("create OpenEverest request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}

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
		return nil, response.StatusCode, &APIError{
			StatusCode: response.StatusCode,
			Message: fmt.Sprintf(
				"OpenEverest request failed with status %d%s",
				response.StatusCode,
				errorMessage(data),
			),
		}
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
