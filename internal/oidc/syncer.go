/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package oidc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"k8s.io/client-go/rest"
)

// DefaultSyncInterval is the default polling interval for guest JWKS key rotation checks.
const DefaultSyncInterval = 5 * time.Minute

// JWKSFetcher retrieves a cluster's OIDC issuer and public JWKS.
type JWKSFetcher interface {
	Fetch(ctx context.Context) (issuer string, jwks json.RawMessage, err error)
}

// KubeJWKSFetcher fetches the local Kubernetes cluster's OIDC discovery issuer
// (/.well-known/openid-configuration) and public signing keys (/openid/v1/jwks).
type KubeJWKSFetcher struct {
	RESTClient rest.Interface
	// IssuerOverride optionally overrides the issuer instead of querying /.well-known/openid-configuration.
	IssuerOverride string
}

// Fetch reads the cluster's issuer and public JWKS from the Kubernetes API server.
func (f *KubeJWKSFetcher) Fetch(ctx context.Context) (string, json.RawMessage, error) {
	if f.RESTClient == nil {
		return "", nil, fmt.Errorf("kubernetes RESTClient cannot be nil")
	}

	issuer := strings.TrimSpace(f.IssuerOverride)
	if issuer == "" {
		discRaw, err := f.RESTClient.Get().AbsPath("/.well-known/openid-configuration").DoRaw(ctx)
		if err != nil {
			return "", nil, fmt.Errorf("failed to fetch /.well-known/openid-configuration: %w", err)
		}
		var disc struct {
			Issuer string `json:"issuer"`
		}
		if err := json.Unmarshal(discRaw, &disc); err != nil {
			return "", nil, fmt.Errorf("failed to parse openid-configuration: %w", err)
		}
		issuer = strings.TrimSpace(disc.Issuer)
	}
	if issuer == "" {
		return "", nil, fmt.Errorf("cluster OIDC issuer is empty")
	}

	jwksRaw, err := f.RESTClient.Get().AbsPath("/openid/v1/jwks").DoRaw(ctx)
	if err != nil {
		return "", nil, fmt.Errorf("failed to fetch /openid/v1/jwks: %w", err)
	}
	normalized, err := validateJWKS(json.RawMessage(jwksRaw))
	if err != nil {
		return "", nil, err
	}
	return issuer, normalized, nil
}

// JWKSSyncer periodically polls a Guest cluster's JWKS and publishes updates
// to the Agreement Exchanger via PUT /members/{memberId}/oidc only when keys change.
// Because Kubernetes publishes both old and new signing keys in /openid/v1/jwks during
// key rotation, this naturally preserves the overlap window without manual intervention.
type JWKSSyncer struct {
	MemberID     string
	ExchangerURL string
	Fetcher      JWKSFetcher
	HTTPClient   *http.Client
	Interval     time.Duration
	// ReportOnly, when true, reports rotated keys to POST /members/{memberId}/oidc/report-rotation
	// instead of directly overwriting trusted keys via PUT (requiring explicit admin promotion).
	ReportOnly bool

	mu       sync.Mutex
	lastHash string
}

// SyncOnce fetches the current issuer + JWKS and pushes an update if the payload changed.
// It returns changed=true when a new/updated payload was published.
func (s *JWKSSyncer) SyncOnce(ctx context.Context) (bool, error) {
	if s.Fetcher == nil {
		return false, fmt.Errorf("fetcher cannot be nil")
	}
	if s.MemberID == "" {
		return false, fmt.Errorf("memberID cannot be empty")
	}
	if strings.TrimSpace(s.ExchangerURL) == "" {
		return false, fmt.Errorf("exchangerURL cannot be empty")
	}

	issuer, jwks, err := s.Fetcher.Fetch(ctx)
	if err != nil {
		return false, err
	}

	payload, err := json.Marshal(PublishOIDCRequest{
		Issuer: issuer,
		JWKS:   jwks,
	})
	if err != nil {
		return false, fmt.Errorf("failed to marshal publish payload: %w", err)
	}

	sum := sha256.Sum256(payload)
	hash := hex.EncodeToString(sum[:])

	s.mu.Lock()
	if hash == s.lastHash {
		s.mu.Unlock()
		return false, nil
	}
	s.mu.Unlock()

	method := http.MethodPut
	endpoint := strings.TrimRight(s.ExchangerURL, "/") + "/members/" + s.MemberID + "/oidc"
	if s.ReportOnly {
		method = http.MethodPost
		endpoint += "/report-rotation"
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(payload))
	if err != nil {
		return false, fmt.Errorf("failed to build publish request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	hc := s.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return false, fmt.Errorf("failed to publish OIDC metadata to %q: %w", endpoint, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return false, fmt.Errorf("agreement exchanger returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	s.mu.Lock()
	s.lastHash = hash
	s.mu.Unlock()
	return true, nil
}

// Run executes SyncOnce immediately and then periodically until ctx is cancelled.
// Errors are passed to onError (if non-nil) without stopping the loop.
func (s *JWKSSyncer) Run(ctx context.Context, onError func(error)) {
	interval := s.Interval
	if interval <= 0 {
		interval = DefaultSyncInterval
	}

	if _, err := s.SyncOnce(ctx); err != nil && onError != nil {
		onError(err)
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := s.SyncOnce(ctx); err != nil && onError != nil {
				onError(err)
			}
		}
	}
}
