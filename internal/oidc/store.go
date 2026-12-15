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
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// MaxJWKSBytes caps the size of a member's public JWKS payload (32 KiB).
	MaxJWKSBytes = 32 << 10
	// MaxJWKSKeys caps the maximum number of public keys allowed per member.
	MaxJWKSKeys = 16
)

var memberIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// MemberOIDCConfig stores a federation member's public OIDC issuer and JWKS.
// No secrets or private keys are ever stored here.
type MemberOIDCConfig struct {
	MemberID    string          `json:"memberId"`
	Issuer      string          `json:"issuer"`
	JWKS        json.RawMessage `json:"jwks"`
	PendingJWKS json.RawMessage `json:"pendingJwks,omitempty"`
	KeysRotated bool            `json:"keysRotated,omitempty"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

// MemberOIDCStore is a thread-safe in-memory registry of member OIDC metadata.
type MemberOIDCStore struct {
	mu      sync.RWMutex
	members map[string]MemberOIDCConfig
}

// NewMemberOIDCStore creates an empty MemberOIDCStore.
func NewMemberOIDCStore() *MemberOIDCStore {
	return &MemberOIDCStore{
		members: make(map[string]MemberOIDCConfig),
	}
}

// Upsert validates and stores a member's OIDC issuer and public JWKS.
func (s *MemberOIDCStore) Upsert(memberID, issuer string, jwks json.RawMessage) (MemberOIDCConfig, error) {
	if !memberIDPattern.MatchString(memberID) {
		return MemberOIDCConfig{}, fmt.Errorf("invalid memberId %q: must match %s", memberID, memberIDPattern.String())
	}
	if err := validateIssuer(issuer); err != nil {
		return MemberOIDCConfig{}, err
	}
	normalizedJWKS, err := validateJWKS(jwks)
	if err != nil {
		return MemberOIDCConfig{}, err
	}

	cfg := MemberOIDCConfig{
		MemberID:  memberID,
		Issuer:    strings.TrimSpace(issuer),
		JWKS:      normalizedJWKS,
		UpdatedAt: time.Now().UTC(),
	}

	s.mu.Lock()
	s.members[memberID] = cfg
	s.mu.Unlock()

	return cfg, nil
}

// Get retrieves a member's OIDC configuration by memberID.
func (s *MemberOIDCStore) Get(memberID string) (MemberOIDCConfig, bool) {
	s.mu.RLock()
	cfg, ok := s.members[memberID]
	s.mu.RUnlock()
	if !ok {
		return MemberOIDCConfig{}, false
	}
	// Return copies of JWKS bytes so callers cannot mutate internal state.
	cfg.JWKS = append(json.RawMessage(nil), cfg.JWKS...)
	if len(cfg.PendingJWKS) > 0 {
		cfg.PendingJWKS = append(json.RawMessage(nil), cfg.PendingJWKS...)
	}
	return cfg, true
}

// ReportRotation records newly observed public keys from a guest as pending without
// automatically trusting them. An authorized operator must call PromotePendingKeys
// to move PendingJWKS into the trusted JWKS set.
func (s *MemberOIDCStore) ReportRotation(memberID, issuer string, jwks json.RawMessage) (MemberOIDCConfig, bool, error) {
	if !memberIDPattern.MatchString(memberID) {
		return MemberOIDCConfig{}, false, fmt.Errorf("invalid memberId %q: must match %s", memberID, memberIDPattern.String())
	}
	if err := validateIssuer(issuer); err != nil {
		return MemberOIDCConfig{}, false, err
	}
	normalizedJWKS, err := validateJWKS(jwks)
	if err != nil {
		return MemberOIDCConfig{}, false, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, ok := s.members[memberID]
	if !ok {
		return MemberOIDCConfig{}, false, fmt.Errorf("member %q not found", memberID)
	}
	if string(cfg.JWKS) == string(normalizedJWKS) {
		return cfg, false, nil
	}

	cfg.PendingJWKS = normalizedJWKS
	cfg.KeysRotated = true
	cfg.UpdatedAt = time.Now().UTC()
	s.members[memberID] = cfg
	return cfg, true, nil
}

// PromotePendingKeys promotes a member's PendingJWKS into the trusted JWKS set
// and clears KeysRotated.
func (s *MemberOIDCStore) PromotePendingKeys(memberID string) (MemberOIDCConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, ok := s.members[memberID]
	if !ok {
		return MemberOIDCConfig{}, fmt.Errorf("member %q not found", memberID)
	}
	if len(cfg.PendingJWKS) == 0 {
		return cfg, fmt.Errorf("member %q has no pending rotated keys to promote", memberID)
	}

	cfg.JWKS = cfg.PendingJWKS
	cfg.PendingJWKS = nil
	cfg.KeysRotated = false
	cfg.UpdatedAt = time.Now().UTC()
	s.members[memberID] = cfg
	return cfg, nil
}

// Delete removes a member's OIDC configuration (e.g. upon offboarding/revocation).
func (s *MemberOIDCStore) Delete(memberID string) bool {
	s.mu.Lock()
	_, existed := s.members[memberID]
	delete(s.members, memberID)
	s.mu.Unlock()
	return existed
}

// List returns sorted member IDs currently registered in the store.
func (s *MemberOIDCStore) List() []string {
	s.mu.RLock()
	ids := make([]string, 0, len(s.members))
	for id := range s.members {
		ids = append(ids, id)
	}
	s.mu.RUnlock()
	sort.Strings(ids)
	return ids
}

func validateIssuer(issuer string) error {
	issuer = strings.TrimSpace(issuer)
	if issuer == "" {
		return fmt.Errorf("issuer cannot be empty")
	}
	u, err := url.Parse(issuer)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("issuer %q must be a valid http(s) URL", issuer)
	}
	return nil
}

func validateJWKS(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("jwks cannot be empty")
	}
	if len(raw) > MaxJWKSBytes {
		return nil, fmt.Errorf("jwks exceeds maximum allowed size of %d bytes", MaxJWKSBytes)
	}
	var parsed struct {
		Keys []json.RawMessage `json:"keys"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("invalid jwks JSON: %w", err)
	}
	if len(parsed.Keys) == 0 {
		return nil, fmt.Errorf("jwks must contain at least one public key in 'keys'")
	}
	if len(parsed.Keys) > MaxJWKSKeys {
		return nil, fmt.Errorf("jwks exceeds maximum allowed key count of %d", MaxJWKSKeys)
	}
	if len(parsed.Keys) > 1 {
		for i, k := range parsed.Keys {
			var meta struct {
				Kid string `json:"kid"`
			}
			if err := json.Unmarshal(k, &meta); err != nil || strings.TrimSpace(meta.Kid) == "" {
				return nil, fmt.Errorf("jwks key at index %d must define a non-empty 'kid' when multiple keys are present", i)
			}
		}
	}
	// Re-marshal compactly to guarantee clean JSON output.
	compact, err := json.Marshal(parsed)
	if err != nil {
		return nil, fmt.Errorf("failed to normalize jwks: %w", err)
	}
	return json.RawMessage(compact), nil
}
