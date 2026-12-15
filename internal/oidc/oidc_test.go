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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const (
	sampleJWKSv1      = `{"keys":[{"kty":"RSA","kid":"key-1","use":"sig","alg":"RS256","n":"abc","e":"AQAB"}]}`
	sampleJWKSOverlap = `{"keys":[{"kty":"RSA","kid":"key-1","use":"sig","alg":"RS256","n":"abc","e":"AQAB"},{"kty":"RSA","kid":"key-2","use":"sig","alg":"RS256","n":"def","e":"AQAB"}]}`
)

func TestHandler_PublishDiscoveryJWKSAndDelete(t *testing.T) {
	store := NewMemberOIDCStore()
	srv := httptest.NewServer(NewHandler(store, "https://ae.example.com"))
	defer srv.Close()

	// 1. Unknown member returns 404
	resp, err := http.Get(srv.URL + "/members/tim-guest/.well-known/openid-configuration")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown member, got %d", resp.StatusCode)
	}

	// 2. Publish member issuer + JWKS via PUT
	payload := `{"issuer":"https://kubernetes.default.svc.cluster.local","jwks":` + sampleJWKSv1 + `}`
	req, err := http.NewRequest(http.MethodPut, srv.URL+"/members/tim-guest/oidc", bytes.NewBufferString(payload))
	if err != nil {
		t.Fatalf("failed to build PUT request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on PUT, got %d", resp.StatusCode)
	}

	// 3. Fetch OIDC discovery document
	resp, err = http.Get(srv.URL + "/members/tim-guest/.well-known/openid-configuration")
	if err != nil {
		t.Fatalf("GET discovery failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on discovery, got %d", resp.StatusCode)
	}
	var doc DiscoveryDocument
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatalf("failed to decode discovery doc: %v", err)
	}
	if doc.Issuer != "https://kubernetes.default.svc.cluster.local" {
		t.Fatalf("unexpected issuer: %q", doc.Issuer)
	}
	if doc.JWKSURI != "https://ae.example.com/members/tim-guest/jwks.json" {
		t.Fatalf("unexpected jwks_uri: %q", doc.JWKSURI)
	}

	// 4. Fetch JWKS document
	resp2, err := http.Get(srv.URL + "/members/tim-guest/jwks.json")
	if err != nil {
		t.Fatalf("GET jwks failed: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on jwks, got %d", resp2.StatusCode)
	}
	if cc := resp2.Header.Get("Cache-Control"); cc == "" {
		t.Fatalf("expected Cache-Control header on jwks response")
	}
	var jwksParsed struct {
		Keys []map[string]any `json:"keys"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&jwksParsed); err != nil {
		t.Fatalf("failed to decode jwks: %v", err)
	}
	if len(jwksParsed.Keys) != 1 || jwksParsed.Keys[0]["kid"] != "key-1" {
		t.Fatalf("unexpected jwks keys: %+v", jwksParsed.Keys)
	}

	// 5. Delete member (revocation/offboarding)
	delReq, _ := http.NewRequest(http.MethodDelete, srv.URL+"/members/tim-guest/oidc", nil)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("DELETE failed: %v", err)
	}
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 on DELETE, got %d", delResp.StatusCode)
	}

	// 6. Deleted member returns 404 again
	resp3, _ := http.Get(srv.URL + "/members/tim-guest/jwks.json")
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", resp3.StatusCode)
	}
}

func TestHandler_ValidationErrors(t *testing.T) {
	store := NewMemberOIDCStore()
	srv := httptest.NewServer(NewHandler(store, ""))
	defer srv.Close()

	cases := []struct {
		name string
		path string
		body string
	}{
		{"invalid issuer", "/members/tim-guest/oidc", `{"issuer":"not-a-url","jwks":` + sampleJWKSv1 + `}`},
		{"empty keys", "/members/tim-guest/oidc", `{"issuer":"https://issuer.local","jwks":{"keys":[]}}`},
		{"malformed jwks", "/members/tim-guest/oidc", `{"issuer":"https://issuer.local","jwks":"bad"}`},
		{"multiple keys missing kid", "/members/tim-guest/oidc", `{"issuer":"https://issuer.local","jwks":{"keys":[{"kty":"RSA","kid":"k1"},{"kty":"RSA"}]}}`},
		{"oversized jwks", "/members/tim-guest/oidc", `{"issuer":"https://issuer.local","jwks":{"keys":[{"kty":"RSA","kid":"k1","n":"` + strings.Repeat("a", MaxJWKSBytes+100) + `"}]}}`},
		{"too many keys", "/members/tim-guest/oidc", `{"issuer":"https://issuer.local","jwks":{"keys":[` + strings.Repeat(`{"kty":"RSA","kid":"k"},`, MaxJWKSKeys) + `{"kty":"RSA","kid":"k"}]}}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, _ := http.NewRequest(http.MethodPut, srv.URL+tc.path, bytes.NewBufferString(tc.body))
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("PUT failed: %v", err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d", resp.StatusCode)
			}
		})
	}
}

type mockFetcher struct {
	mu     sync.Mutex
	issuer string
	jwks   string
}

func (m *mockFetcher) Fetch(_ context.Context) (string, json.RawMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.issuer, json.RawMessage(m.jwks), nil
}

func TestJWKSSyncer_SkipsUnchangedAndPublishesRotationOverlap(t *testing.T) {
	store := NewMemberOIDCStore()
	srv := httptest.NewServer(NewHandler(store, ""))
	defer srv.Close()

	fetcher := &mockFetcher{
		issuer: "https://kubernetes.default.svc.cluster.local",
		jwks:   sampleJWKSv1,
	}
	syncer := &JWKSSyncer{
		MemberID:     "tim-guest",
		ExchangerURL: srv.URL,
		Fetcher:      fetcher,
		HTTPClient:   srv.Client(),
	}

	// First sync publishes initial JWKS
	changed, err := syncer.SyncOnce(context.Background())
	if err != nil || !changed {
		t.Fatalf("expected first sync changed=true, err=nil; got changed=%v err=%v", changed, err)
	}

	// Second sync with identical JWKS is a no-op
	changed, err = syncer.SyncOnce(context.Background())
	if err != nil || changed {
		t.Fatalf("expected second sync changed=false, err=nil; got changed=%v err=%v", changed, err)
	}

	// Simulate Kubernetes key rotation adding key-2 alongside key-1 (overlap window)
	fetcher.mu.Lock()
	fetcher.jwks = sampleJWKSOverlap
	fetcher.mu.Unlock()

	changed, err = syncer.SyncOnce(context.Background())
	if err != nil || !changed {
		t.Fatalf("expected rotation sync changed=true, err=nil; got changed=%v err=%v", changed, err)
	}

	// Verify store now serves both old and new keys
	cfg, ok := store.Get("tim-guest")
	if !ok {
		t.Fatalf("expected tim-guest in store")
	}
	var parsed struct {
		Keys []map[string]any `json:"keys"`
	}
	if err := json.Unmarshal(cfg.JWKS, &parsed); err != nil {
		t.Fatalf("failed to parse stored JWKS: %v", err)
	}
	if len(parsed.Keys) != 2 {
		t.Fatalf("expected 2 overlapping keys after rotation, got %d", len(parsed.Keys))
	}
}

func TestHandler_ReportRotationAndExplicitPromotion(t *testing.T) {
	store := NewMemberOIDCStore()
	srv := httptest.NewServer(NewHandler(store, "https://ae.example.com"))
	defer srv.Close()

	// 1. Initial trusted registration via PUT
	putBody := `{"issuer":"https://oidc.tim.example.com","jwks":` + sampleJWKSv1 + `}`
	putReq, _ := http.NewRequest(http.MethodPut, srv.URL+"/members/tim-guest/oidc", bytes.NewBufferString(putBody))
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil || putResp.StatusCode != http.StatusOK {
		t.Fatalf("initial PUT failed: err=%v resp=%v", err, putResp)
	}
	putResp.Body.Close()

	// 2. Guest reports rotated keys via POST /report-rotation (must NOT auto-trust!)
	rotBody := `{"issuer":"https://oidc.tim.example.com","jwks":` + sampleJWKSOverlap + `}`
	rotResp, err := http.Post(srv.URL+"/members/tim-guest/oidc/report-rotation", "application/json", bytes.NewBufferString(rotBody))
	if err != nil || rotResp.StatusCode != http.StatusOK {
		t.Fatalf("report-rotation failed: err=%v resp=%v", err, rotResp)
	}
	var reported MemberOIDCConfig
	if err := json.NewDecoder(rotResp.Body).Decode(&reported); err != nil {
		t.Fatalf("failed to decode report-rotation response: %v", err)
	}
	rotResp.Body.Close()
	if !reported.KeysRotated || len(reported.PendingJWKS) == 0 {
		t.Fatalf("expected KeysRotated=true and PendingJWKS populated, got %+v", reported)
	}

	// 3. Trusted /jwks.json MUST still serve only key-1 until promoted
	jwksResp, _ := http.Get(srv.URL + "/members/tim-guest/jwks.json")
	var beforePromote struct {
		Keys []map[string]any `json:"keys"`
	}
	_ = json.NewDecoder(jwksResp.Body).Decode(&beforePromote)
	jwksResp.Body.Close()
	if len(beforePromote.Keys) != 1 {
		t.Fatalf("expected trusted JWKS to stay at 1 key before promotion, got %d", len(beforePromote.Keys))
	}

	// 4. Admin explicitly promotes pending keys via POST /promote
	promResp, err := http.Post(srv.URL+"/members/tim-guest/oidc/promote", "application/json", nil)
	if err != nil || promResp.StatusCode != http.StatusOK {
		t.Fatalf("promote failed: err=%v resp=%v", err, promResp)
	}
	var promoted MemberOIDCConfig
	_ = json.NewDecoder(promResp.Body).Decode(&promoted)
	promResp.Body.Close()
	if promoted.KeysRotated || len(promoted.PendingJWKS) != 0 {
		t.Fatalf("expected KeysRotated=false and PendingJWKS cleared after promote, got %+v", promoted)
	}

	// 5. Now /jwks.json serves both overlapping keys
	jwksResp2, _ := http.Get(srv.URL + "/members/tim-guest/jwks.json")
	var afterPromote struct {
		Keys []map[string]any `json:"keys"`
	}
	_ = json.NewDecoder(jwksResp2.Body).Decode(&afterPromote)
	jwksResp2.Body.Close()
	if len(afterPromote.Keys) != 2 {
		t.Fatalf("expected 2 keys after promotion, got %d", len(afterPromote.Keys))
	}
}
