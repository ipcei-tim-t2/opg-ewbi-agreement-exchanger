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
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

const (
	maxBodyBytes     = 64 << 10 // 64 KiB (room for issuer + up to 32 KiB JWKS)
	jwksCacheControl = "public, max-age=300"
)

// PublishOIDCRequest is the JSON payload accepted by PUT /members/{memberId}/oidc.
type PublishOIDCRequest struct {
	Issuer string          `json:"issuer"`
	JWKS   json.RawMessage `json:"jwks"`
}

// DiscoveryDocument is the minimal OIDC Discovery document served at
// GET /members/{memberId}/.well-known/openid-configuration.
type DiscoveryDocument struct {
	Issuer  string `json:"issuer"`
	JWKSURI string `json:"jwks_uri"`
}

// NewHandler returns an HTTP handler implementing the common Agreement Exchanger
// OIDC publish/discovery API:
//   - PUT    /members/{memberId}/oidc
//   - POST   /members/{memberId}/oidc/report-rotation
//   - POST   /members/{memberId}/oidc/promote
//   - DELETE /members/{memberId}/oidc
//   - GET    /members/{memberId}/.well-known/openid-configuration
//   - GET    /members/{memberId}/jwks.json
//   - GET    /healthz
//
// If publicBaseURL is empty, jwks_uri is derived dynamically from the incoming request Host.
func NewHandler(store *MemberOIDCStore, publicBaseURL string) http.Handler {
	base := strings.TrimRight(strings.TrimSpace(publicBaseURL), "/")
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	mux.HandleFunc("PUT /members/{memberId}/oidc", func(w http.ResponseWriter, r *http.Request) {
		memberID := r.PathValue("memberId")
		body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "failed to read request body")
			return
		}
		var req PublishOIDCRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
			return
		}

		cfg, err := store.Upsert(memberID, req.Issuer, req.JWKS)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(cfg)
	})

	mux.HandleFunc("POST /members/{memberId}/oidc/report-rotation", func(w http.ResponseWriter, r *http.Request) {
		memberID := r.PathValue("memberId")
		body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "failed to read request body")
			return
		}
		var req PublishOIDCRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
			return
		}

		cfg, _, err := store.ReportRotation(memberID, req.Issuer, req.JWKS)
		if err != nil {
			status := http.StatusBadRequest
			if strings.Contains(err.Error(), "not found") {
				status = http.StatusNotFound
			}
			writeJSONError(w, status, err.Error())
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(cfg)
	})

	mux.HandleFunc("POST /members/{memberId}/oidc/promote", func(w http.ResponseWriter, r *http.Request) {
		memberID := r.PathValue("memberId")
		cfg, err := store.PromotePendingKeys(memberID)
		if err != nil {
			status := http.StatusConflict
			if strings.Contains(err.Error(), "not found") {
				status = http.StatusNotFound
			}
			writeJSONError(w, status, err.Error())
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(cfg)
	})

	mux.HandleFunc("DELETE /members/{memberId}/oidc", func(w http.ResponseWriter, r *http.Request) {
		memberID := r.PathValue("memberId")
		if !store.Delete(memberID) {
			writeJSONError(w, http.StatusNotFound, "member not found")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("GET /members/{memberId}/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		memberID := r.PathValue("memberId")
		cfg, ok := store.Get(memberID)
		if !ok {
			writeJSONError(w, http.StatusNotFound, "member not found")
			return
		}

		effectiveBase := base
		if effectiveBase == "" {
			scheme := "http"
			if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
				scheme = "https"
			}
			effectiveBase = scheme + "://" + r.Host
		}

		doc := DiscoveryDocument{
			Issuer:  cfg.Issuer,
			JWKSURI: effectiveBase + "/members/" + memberID + "/jwks.json",
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", jwksCacheControl)
		_ = json.NewEncoder(w).Encode(doc)
	})

	mux.HandleFunc("GET /members/{memberId}/jwks.json", func(w http.ResponseWriter, r *http.Request) {
		memberID := r.PathValue("memberId")
		cfg, ok := store.Get(memberID)
		if !ok {
			writeJSONError(w, http.StatusNotFound, "member not found")
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", jwksCacheControl)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(cfg.JWKS)
	})

	return mux
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
