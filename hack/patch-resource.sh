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
          "rules": {
            "Set": [
              {
                "id": "data-residency",
                "description": "Data must remain in Italy.",
                "target": "host",
                "onViolation": "abort",
                "priority": 10,
                "constraint": [
                  {
                    "leftOperand": "spatial",
                    "operator": "eq",
                    "rightOperand": "Italy",
                    "dataType": "string"
                  }
                ]
              },
              {
                "id": "iso-27001-compliance",
                "description": "Must comply with ISO/IEC 27001:2022.",
                "target": "guest",
                "onViolation": "warn",
                "priority": 5,
                "constraint": [
                  {
                    "leftOperand": "complianceStandard",
                    "operator": "eq",
                    "rightOperand": "ISO/IEC 27001:2022",
                    "dataType": "string"
                  }
                ]
              }
            ]
          }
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
