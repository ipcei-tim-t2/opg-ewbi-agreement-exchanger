# Federated OIDC Discovery & JWKS API

This document describes the OIDC member metadata and JWKS discovery module (`internal/oidc` and `cmd/oidc-jwks-server`) supporting secretless workload identity federation (RFC 7523) between Guest and Host operators.

## Purpose

Instead of exchanging static kubeconfigs or long-lived `client_secret` values, a Guest operator publishes its cluster OIDC `issuer` and public signing keys (`/openid/v1/jwks`). The Host Identity Provider (e.g., Keycloak 26+ using its `kubernetes` Identity Provider with `federated-jwt`) verifies incoming Guest Projected ServiceAccount Tokens against these public keys.

Exposing standard OIDC discovery endpoints (`/.well-known/openid-configuration` and `/jwks.json`) per member provides a common interface that works identically across both centralized and peer-to-peer Agreement Exchanger deployments, even when the Guest cluster's API server is behind a firewall.

## How It Works

```mermaid
sequenceDiagram
    autonumber
    participant G as Guest Cluster (JWKSSyncer / FM)
    participant AE as Agreement Exchanger (oidc-jwks-server)
    participant KC as Host IdP (Keycloak 26 federated-jwt)
    participant API as Host API Server

    Note over G,AE: 1. Onboarding (once)
    G->>AE: PUT /members/{id}/oidc (issuer + public /openid/v1/jwks)

    Note over G,API: 2. Runtime authentication (zero client_secret)
    G->>KC: POST /token (client_assertion = kubelet Projected SA Token)
    KC->>AE: GET /members/{id}/.well-known/openid-configuration + /jwks.json (cached)
    KC-->>G: Short-lived Host Bearer JWT
    G->>API: Authorization: Bearer Host JWT

    Note over G,AE: 3. Key rotation (explicit promotion)
    G->>AE: POST /members/{id}/oidc/report-rotation (new overlapping JWKS)
    Note right of AE: Stored in pendingJwks (keysRotated=true); /jwks.json unchanged
    AE->>AE: Authorized operator calls POST /members/{id}/oidc/promote
```

1. **Onboarding:** the Guest publishes its public `issuer` and `/openid/v1/jwks` to the Agreement Exchanger via `PUT /members/{memberId}/oidc`. On the Host, Keycloak's `kubernetes` Identity Provider points `issuerDiscoveryUrl` to `/members/{memberId}`.
2. **Runtime:** the Guest Federation Manager presents its auto-rotated Projected ServiceAccount Token as an RFC 7523 `client_assertion` to the Host IdP. The Host IdP verifies the signature using the cached JWKS from the Agreement Exchanger and issues a short-lived Host Bearer JWT.
3. **Key rotation:** `JWKSSyncer` periodically polls the Guest cluster's `/openid/v1/jwks` and reports changes via `POST /members/{memberId}/oidc/report-rotation`. Rotated keys stay in `pendingJwks` until an authorized operator verifies and promotes them via `POST /members/{memberId}/oidc/promote`.

## HTTP API

| Method & Path | Description |
| :--- | :--- |
| `PUT /members/{memberId}/oidc` | Registers or updates a member's trusted `issuer` and public `jwks` (intended for authenticated onboarding/admin channels). |
| `POST /members/{memberId}/oidc/report-rotation` | Records newly observed Guest keys in `pendingJwks` and sets `keysRotated: true` without overwriting the currently trusted `jwks`. |
| `POST /members/{memberId}/oidc/promote` | Explicitly promotes `pendingJwks` into the trusted `jwks` set and clears `keysRotated` (authorized operator action). |
| `DELETE /members/{memberId}/oidc` | Removes a member's OIDC metadata upon offboarding or revocation. |
| `GET /members/{memberId}/.well-known/openid-configuration` | Returns a minimal OIDC discovery document (`issuer` and `jwks_uri`) consumable via `issuerDiscoveryUrl`. |
| `GET /members/{memberId}/jwks.json` | Returns the member's trusted public JWKS with `Cache-Control: public, max-age=300`. |
| `GET /healthz` | Liveness/readiness probe. |

### Example Publish Payload (`PUT /members/{memberId}/oidc`)

```json
{
  "issuer": "https://oidc.tim.example.com",
  "jwks": {
    "keys": [
      {
        "kty": "RSA",
        "kid": "key-2026-01",
        "use": "sig",
        "alg": "RS256",
        "n": "...",
        "e": "AQAB"
      }
    ]
  }
}
```

## Security & Hardening

- **Public material only:** no private keys, bearer tokens, or `client_secret` values are ever stored or served.
- **Explicit key-rotation promotion:** a short-lived Guest workload token must never be trusted to overwrite a member's root-of-trust keys directly. When `JWKSSyncer` runs with `ReportOnly: true`, rotated keys are sent to `/report-rotation` and held in `pendingJwks` until an authorized operator promotes them via `/promote`.
- **Input bounds:** requests are capped at `64 KiB` total body size, `32 KiB` per `jwks`, and at most `16` keys per member. When multiple keys are present (e.g., during key rotation overlap), every key must specify a non-empty `kid`.
- **Unique cluster issuers:** when multiple Guest clusters share a single Host Keycloak 26 realm, each Guest cluster must configure a unique `--service-account-issuer` (Keycloak enforces unique `issuer` URLs across `kubernetes` Identity Providers in the same realm).
- **Caching & availability:** Host IdPs cache the fetched JWKS locally, keeping the Agreement Exchanger out of the runtime authentication path during transient outages.

## Running Locally

Start the standalone server with automatic JWKS polling from a local Kubernetes context:

```bash
go run ./cmd/oidc-jwks-server \
  --listen-addr=:8889 \
  --public-base-url=http://host.docker.internal:8889 \
  --sync-member-id=tim-guest \
  --kube-context=kind-originatingop \
  --sync-interval=30s
```

Run the unit tests:

```bash
go test -v ./internal/oidc/...
```
