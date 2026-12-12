#!/usr/bin/env bash
set -euo pipefail

# Usage:
#   ./hack/patch-resource.sh discovery <name> {accepted|denied|storefront}
#   ./hack/patch-resource.sh agreement <name> status

NAMESPACE="host"

error() {
  echo "Error: $*" >&2
  exit 1
}

[[ $# -eq 3 ]] ||
  error "Usage: $0 {discovery|agreement} <name> <case>."
RESOURCE_TYPE="$1"
RESOURCE_NAME="$2"
PATCH_CASE="${3^^}"
[[ -n "$RESOURCE_NAME" ]] || error "Resource name cannot be empty."

case "$RESOURCE_TYPE" in
  discovery)
    KUBECTL_RESOURCE="partnerdiscoveries"
    case "$PATCH_CASE" in
      ACCEPTED|DENIED)
        PATCH="{\"status\":{\"bypassNegotiation\":\"${PATCH_CASE}\"}}"
        ;;
      STOREFRONT)
        PATCH='{
        "status": {
          "latestVersionId": "policy-v1",
          "regions": [
            {
              "name": "Norther Italy",
              "regionId": "IT001",
              "country": "Italy",
              "features": {
                "hcpEnabled": true,
                "gpuAcceleration": true
              }
            },
            {
              "name": "Center Italy",
              "regionId": "IT002",
              "country": "Italy",
              "features": {
                "energyConsumption": 65,
                "slaTier": "gold"
              }
            },
            {
              "name": "South Italy",
              "regionId": "IT003",
              "country": "Italy",
              "features": {
                "renewableEnergy": true,
                "dataCenterTier": "tier-3"
              }
            }
          ],
          "rules": [
            {
              "id": "RULE001",
              "description": "Data must remain in Italy.",
              "target": "HOST",
              "onViolation": "ABORT",
              "expression": "input.region.country == \"Italy\""
            },
            {
              "id": "RULE002",
              "description": "Must comply with ISO/IEC 27001:2022.",
              "target": "GUEST",
              "onViolation": "WARN",
              "expression": "input.complianceStandard == \"ISO/IEC 27001:2022\""
            }
          ]
        }
      }'
        ;;
      *)
        error "Discovery case must be 'accepted', 'denied', or 'storefront'."
        ;;
    esac
    ;;
  agreement)
    [[ "$PATCH_CASE" == "STATUS" ]] || error "Agreement case must be 'status'."
    KUBECTL_RESOURCE="federationagreements"
    PATCH='{"status":{}}'
    ;;
  *)
    error "Resource type must be 'discovery' or 'agreement'."
    ;;
esac

kubectl patch "$KUBECTL_RESOURCE" "$RESOURCE_NAME" \
  --namespace "$NAMESPACE" \
  --subresource=status \
  --type=merge \
  --patch "$PATCH" >/dev/null

echo "Patch case '${PATCH_CASE}' completed successfully for ${RESOURCE_TYPE} '${RESOURCE_NAME}' in namespace '${NAMESPACE}'."
