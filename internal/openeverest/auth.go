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
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/openeverest/mcp-server/internal/config"
)

const tokenRefreshSkew = 30 * time.Second

type credentialProvider interface {
	Bearer(context.Context) (string, error)
	Invalidate() bool
}

type rotatingCredentials struct {
	client       *http.Client
	tokenURL     string
	username     string
	password     string
	mu           sync.Mutex
	accessToken  string
	refreshToken string
	accessExpiry time.Time
	now          func() time.Time
}

type tokenRequest struct {
	GrantType    string `json:"grant_type"`
	Username     string `json:"username,omitempty"`
	Password     string `json:"password,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token,omitempty"`
}

func newCredentialProvider(httpClient *http.Client, tokenURL string, cfg config.Config) credentialProvider {
	return &rotatingCredentials{
		client:       httpClient,
		tokenURL:     tokenURL,
		username:     cfg.Username,
		password:     cfg.Password,
		accessToken:  cfg.AccessToken,
		refreshToken: cfg.RefreshToken,
		accessExpiry: jwtExpiry(cfg.AccessToken),
		now:          time.Now,
	}
}

func (p *rotatingCredentials) Bearer(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	now := p.now()
	if p.accessToken != "" && (p.accessExpiry.IsZero() || now.Add(tokenRefreshSkew).Before(p.accessExpiry)) {
		return p.accessToken, nil
	}
	if p.refreshToken != "" {
		token, err := p.exchange(ctx, tokenRequest{
			GrantType:    "refresh_token",
			RefreshToken: p.refreshToken,
		})
		if err == nil || p.username == "" {
			return token, err
		}
	}
	if p.username != "" {
		return p.exchange(ctx, tokenRequest{
			GrantType: "password",
			Username:  p.username,
			Password:  p.password,
		})
	}
	return "", fmt.Errorf("no usable OpenEverest credentials")
}

func (p *rotatingCredentials) Invalidate() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.refreshToken == "" && p.username == "" {
		return false
	}
	p.accessToken = ""
	p.accessExpiry = time.Time{}
	return true
}

func (p *rotatingCredentials) exchange(ctx context.Context, request tokenRequest) (string, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return "", fmt.Errorf("encode token request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.tokenURL, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	response, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request OpenEverest token: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 64*1024+1))
	if err != nil {
		return "", fmt.Errorf("read OpenEverest token response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("OpenEverest token request failed with status %d%s", response.StatusCode, errorMessage(data))
	}

	var token tokenResponse
	if err := json.Unmarshal(data, &token); err != nil {
		return "", fmt.Errorf("decode OpenEverest token response: %w", err)
	}
	if token.AccessToken == "" {
		return "", fmt.Errorf("OpenEverest token response did not contain an access token")
	}
	p.accessToken = token.AccessToken
	p.accessExpiry = jwtExpiry(token.AccessToken)
	if token.ExpiresIn > 0 {
		p.accessExpiry = p.now().Add(time.Duration(token.ExpiresIn) * time.Second)
	}
	if token.RefreshToken != "" {
		p.refreshToken = token.RefreshToken
	}
	return p.accessToken, nil
}

func jwtExpiry(token string) time.Time {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}
	}
	var claims struct {
		Expiry int64 `json:"exp"`
	}
	if json.Unmarshal(payload, &claims) != nil || claims.Expiry == 0 {
		return time.Time{}
	}
	return time.Unix(claims.Expiry, 0)
}
