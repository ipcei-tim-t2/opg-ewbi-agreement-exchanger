# Deployment Guide

This document describes how to deploy and manage the Agreement Exchanger Operator.

## Prerequisites

- Docker Engine 27.0+.
- kind v0.29.0+.
- kubectl v1.37.0+.
- Helm 3.16.0+.
- Go 1.26.0+.
- GNU Make 4.3+.

## Getting Started

### Generate code and manifests

Prepare the generated code and Kubernetes manifests. `make generate` updates generated Go code. `make manifests` regenerates CRDs and RBAC resources.

```sh
make generate
make manifests
```

### Generate the Helm Chart

The checked-in Helm chart is in `dist/chart`. If the chart is missing or API, CRD, or RBAC changes need to be reflected in it, regenerate the chart with:

```sh
bash hack/build-chart
```

## Local Deploy

> **Note:** The following guide is for a **test deployment** using a local kind cluster named `federation`, with the `guest` and `host` namespaces. It installs the Helm chart in both namespaces using the same local image. The cluster-scoped CRDs are installed only with the first release.

### 1. Setup the local KinD cluster

#### 1A. Create the local cluster and set its context as the current kubectl context:

```sh
kind create cluster --name federation --image kindest/node:v1.32.0
```

#### 1B. Create the two namespaces used for the test deployment:

```sh
kubectl create namespace guest
kubectl create namespace host
```

### 2. Configure guest access

#### 2A. Apply the guest identity to the host cluster

Apply the ServiceAccount and its namespace-scoped permissions to `host`:

```sh
kubectl apply -f config/samples/sa-guest.yaml
```

#### 2B. Create the kubeconfig

> **Note:** Guest-to-host access uses the ServiceAccount defined in `config/samples/sa-guest.yaml`, which must be created in the host namespace. Configure the guest kubeconfig with this identity rather than a Kind administrator account, so the operator uses the intended namespace-scoped permissions. The current protection policy (i.e., `host_delete_protection_policy.yaml`) exempts this ServiceAccount so guest finalizers can clean up remote copies; the controller manager is not exempt.
>
> Guest resources reference a kubeconfig through `k8sOptions`.
>
> ```yaml
> k8sOptions:
>   namespace: host
>   secretName: kubeconfig-secret
>   contextName: host
> ```
>
> Here, `namespace` is the remote target namespace; `secretName` names a Secret in the guest resource's namespace that stores the kubeconfig under the `kubeconfig` key; `contextName` selects the host context in the kubeconfig.
>
> Customize these kubeconfig fields:
>
> | Kubeconfig field | Value |
> | --- | --- |
> | `clusters[0].cluster.server` | `https://kubernetes.default.svc:443` for this test. For a separate host cluster, use an API endpoint reachable from the guest operator Pod. |
> | `clusters[0].cluster.certificate-authority-data` | The host cluster CA data, retrieved from the Kind kubeconfig in step 2C. |
> | `users[0].user.token` | The token for `guest-sa-agreement-katalis`, generated in step 2D. |
> | `contexts[0].name` | `host`, matching `k8sOptions.contextName` in the guest resources. The context must refer to the cluster and user above. |
> | `current-context` | `host`. The operator selects the context named by `k8sOptions.contextName`. |

Create the guest-to-host kubeconfig by copying the sample to `$HOME/.kube/katalis_local_host_kubeconfig.yaml`:

```sh
mkdir -p "$HOME/.kube"
cp config/samples/katalis_local_host_kubeconfig.yaml \
  "$HOME/.kube/katalis_local_host_kubeconfig.yaml"
```

#### 2C. Replace certificate-authority-data 
Export the `federation` cluster to the default Kind kubeconfig at `$HOME/.kube/config`, then read its CA data. This is the host-side kubeconfig, not the guest kubeconfig created above. Replace `REPLACE_WITH_HOST_CA_DATA` in the guest kubeconfig with the command output:

```sh
kubectl config view --raw --minify \
  -o jsonpath='{.clusters[0].cluster.certificate-authority-data}'
```

#### 2D. Replace token

Generate a time-limited token for the ServiceAccount. Replace `REPLACE_WITH_SERVICE_ACCOUNT_TOKEN` in `$HOME/.kube/katalis_local_host_kubeconfig.yaml` with the command output:

```sh
kubectl -n host \
  create token guest-sa-agreement-katalis --duration=720h
```

The token duration can be changed based on the test requirements. Make sure the cluster policy allows the requested duration.

#### 2E. Store the kubeconfig Secret in guest

The guest resources refer to `kubeconfig-secret` in namespace `guest`. Create it from the completed kubeconfig file:

```sh
kubectl create secret generic kubeconfig-secret -n guest \
  --from-file=kubeconfig="$HOME/.kube/katalis_local_host_kubeconfig.yaml"
```

> **Important:** Keep the kubeconfig and token out of source control. The token expires, so regenerate it and update the Secret for longer test sessions.

### 3. Build the image

Export the image tag before building. Keep using the same shell for the following steps so `VERSION` remains available:

```sh
export VERSION=1.0.0-local
make docker-build IMG="agreement-exchanger-operator:${VERSION}"
```

### 4. Deploy with Helm

The chart is available in `dist/chart`. Install one release into each namespace, overriding the image repository and tag to use the local image built above. The CRDs are cluster-scoped, so install them with the `guest` release only. The `host` release reuses those CRDs.

```sh
helm upgrade --install agreement-exchanger dist/chart \
  --namespace guest \
  --set crd.enabled=true \
  --set manager.image.repository=agreement-exchanger-operator \
  --set "manager.image.tag=${VERSION}" \
  --wait

helm upgrade --install agreement-exchanger dist/chart \
  --namespace host \
  --set crd.enabled=false \
  --set manager.image.repository=agreement-exchanger-operator \
  --set "manager.image.tag=${VERSION}" \
  --wait
```

`helm upgrade --install` creates each release if it does not exist and upgrades it on subsequent runs. The `--wait` option waits for the resources to become ready before returning.

### 5. Application Tests

> **Hint**: Make working copies of the [sample manifests](../config/samples/), for example at `/tmp/partnerdiscovery-guest.yaml` and `/tmp/federationagreement-guest.yaml`. Remove each copy's entire `status` section: these fields are populated by the Host, not applied by the Guest.

#### 5a. PartnerDiscovery Test

Apply the prepared PartnerDiscovery copy to the guest namespace:

```sh
kubectl apply -f /tmp/partnerdiscovery-guest.yaml
```

For this local test deployment, simulate a host response by patching the host-side discovery with [`patch-resource.sh`](../hack/patch-resource.sh). The command takes the resource type, resource name in the Host namespace, and a test case:

```sh
./hack/patch-resource.sh discovery <name> <case>
```

For a discovery, `<case>` can be `accepted` or `denied` to simulate bypass negotiation, or `storefront` to populate the policy version, regions, and rules. 

#### 5b. FederationAgreement Test

In the prepared FederationAgreement copy, set `spec.latestVersionId` and `spec.preAgreementContextId` to the values reported in the guest-side PartnerDiscovery status. Both fields are required. Apply the FederationAgreement only after setting these values:

```sh
kubectl apply -f /tmp/federationagreement-guest.yaml
```

To simulate the host processing the agreement, patch the host-side resource:

```sh
./hack/patch-resource.sh agreement <name> <case>
```

Where `<case>` at moment can be `status` that does nothing.

### 6. Cleanup

Remove the resources:
```sh
kubectl -n guest delete partnerdiscovery,federationagreement --all
```

Uninstall both Helm releases:

```sh
helm uninstall agreement-exchanger --namespace host
helm uninstall agreement-exchanger --namespace guest
```

Remove the guest-to-host kubeconfig created in `$HOME/.kube`:

```sh
rm -f "$HOME/.kube/katalis_local_host_kubeconfig.yaml"
```

Delete the local test cluster:

```sh
kind delete cluster --name federation
```