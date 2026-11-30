#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
IMG="${IMG:-agreement-exchanger-operator:1.0.0-local}"

cd "$ROOT_DIR"
make build-installer IMG="$IMG"
rm -rf dist/chart
kubebuilder edit --plugins=helm/v2-alpha

CHART_DIR="$ROOT_DIR/dist/chart"
VALUES="$CHART_DIR/values.yaml"
MANAGER="$CHART_DIR/templates/manager/manager.yaml"
FEDERATIONAGREEMENTS="$CHART_DIR/templates/crd/federationagreements.policy.opg.ewbi.katalis.com.yaml"
RESOURCEDISCOVERIES="$CHART_DIR/templates/crd/resourcediscoveries.policy.opg.ewbi.katalis.com.yaml"

for file in "$VALUES" "$MANAGER" "$FEDERATIONAGREEMENTS" "$RESOURCEDISCOVERIES"; do
  if [[ ! -f "$file" ]]; then
    echo "Missing generated chart file: $file" >&2
    exit 1
  fi
done

if grep -Fqx '# fullnameOverride: ""' "$VALUES"; then
  sed -i 's/^# fullnameOverride: ""$/fullnameOverride: katalis-fm-ewbi/' "$VALUES"
elif ! grep -Fqx 'fullnameOverride: katalis-fm-ewbi' "$VALUES"; then
  echo "Unexpected fullnameOverride in $VALUES" >&2
  exit 1
fi

if grep -Fq '"suffix" "controller-manager" "context" $' "$MANAGER"; then
  sed -i 's/"suffix" "controller-manager" "context" \$/"suffix" "operator-agreement" "context" \$/' "$MANAGER"
elif ! grep -Fq '"suffix" "operator-agreement" "context" $' "$MANAGER"; then
  echo "Unexpected manager Deployment name in $MANAGER" >&2
  exit 1
fi

for directory in "$CHART_DIR/templates/rbac" "$CHART_DIR/templates/extras"; do
  if [[ ! -d "$directory" ]]; then
    echo "Missing generated chart templates: $directory" >&2
    exit 1
  fi
  while IFS= read -r -d '' file; do
    sed -i -E \
      's/\(dict "suffix" "([^"]+)" "context" \$\)/(dict "suffix" (printf "%s-%s" "\1" $.Release.Namespace) "context" $)/g' \
      "$file"
  done < <(find "$directory" -maxdepth 1 -type f -name '*.yaml' -print0)
done

if grep -R -nE \
  'include "opg-ewbi-agreement-exchanger\.resourceName" \(dict "suffix" "[^"]+" "context" \$\)' \
  "$CHART_DIR/templates/rbac" "$CHART_DIR/templates/extras"; then
  echo "Found RBAC or policy names without a release namespace suffix" >&2
  exit 1
fi

grep -Fqx 'fullnameOverride: katalis-fm-ewbi' "$VALUES"
grep -Fq '"suffix" "operator-agreement" "context" $' "$MANAGER"
grep -Fxq '    - agreement' "$FEDERATIONAGREEMENTS"
grep -Fxq '    - discovery' "$RESOURCEDISCOVERIES"
