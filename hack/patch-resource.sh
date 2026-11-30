#!/usr/bin/env bash
set -euo pipefail

# Usage:
#   ./hack/patch-resource.sh -r discovery <name>
#   ./hack/patch-resource.sh -r agreement <name>

NAMESPACE="host"

error() {
  echo "Error: $*" >&2
  exit 1
}

[[ $# -eq 3 && "$1" == "-r" ]] || error "Usage: $0 -r {discovery|agreement} <name>."
RESOURCE_TYPE="$2"
RESOURCE_NAME="$3"
[[ -n "$RESOURCE_NAME" ]] || error "Resource name cannot be empty."

case "$RESOURCE_TYPE" in
  discovery)
    kubectl patch resourcediscoveries "$RESOURCE_NAME" \
      --namespace "$NAMESPACE" \
      --subresource=status \
      --type=merge \
      --patch '{
        "status": {
          "latestVersionId": "policy-v1",
          "regions": [
            {
              "name": "Norther Italy",
              "country": "Italy",
              "features": {
                "hcpEnabled": true,
                "gpuAcceleration": true
              }
            },
            {
              "name": "Center Italy",
              "country": "Italy",
              "features": {
                "energyConsumption": 65,
                "slaTier": "gold"
              }
            },
            {
              "name": "South Italy",
              "country": "Italy",
              "features": {
                "renewableEnergy": true,
                "dataCenterTier": "tier-3"
              }
            }
          ],
          "rules": [
            {
              "id": "dataresidency",
              "name": "Data residency",
              "description": "Data must remain in Italy.",
              "value": "Italy"
            },
            {
              "id": "datadeletionuponexit",
              "name": "Data deletion upon exit",
              "description": "Data is deleted when the guest exits the federation.",
              "value": "true"
            }
          ]
        }
      }' >/dev/null
    echo "Patch completed successfully for ResourceDiscovery '${RESOURCE_NAME}' in namespace '${NAMESPACE}'."
    ;;
  agreement)
    kubectl patch federationagreements "$RESOURCE_NAME" \
      --namespace "$NAMESPACE" \
      --subresource=status \
      --type=merge \
      --patch '{"status":{}}' >/dev/null
    echo "Patch completed successfully for FederationAgreement '${RESOURCE_NAME}' in namespace '${NAMESPACE}'."
    ;;
  *)
    error "Resource type must be 'discovery' or 'agreement'."
    ;;
esac
