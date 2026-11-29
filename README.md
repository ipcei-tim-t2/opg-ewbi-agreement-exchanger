# opg-ewbi-agreement-exchanger

The Agreement Exchanger is a Katalis architectural component that supports the pre-federation phase, where the Guest and Host partners establish a federation contract.

## Description

Before a federation can begin, its two partners—the Guest and the Host—must agree on a federation contract. The Agreement Exchanger supports this pre-federation process within Katalis, providing the foundation for the partners to proceed with federation. This repository contains the Kubernetes operator and its custom resources for representing the federation agreement and related resource discovery in the cluster.

## Getting Started

### Prerequisites
- go version v1.26.0+
- docker version 17.03+.
- kubectl version v1.11.3+.
- Access to a Kubernetes v1.11.3+ cluster.

### To Deploy on the cluster
**Build and push your image to the location specified by `IMG`:**

```sh
make docker-build docker-push IMG=<some-registry>/opg-ewbi-agreement-exchanger:tag
```

**NOTE:** This image ought to be published in the personal registry you specified.
And it is required to have access to pull the image from the working environment.
Make sure you have the proper permission to the registry if the above commands don’t work.

**Install the CRDs into the cluster:**

```sh
make install
```

**Deploy the Manager to the cluster with the image specified by `IMG`:**

```sh
make deploy IMG=<some-registry>/opg-ewbi-agreement-exchanger:tag
```

> **NOTE**: If you encounter RBAC errors, you may need to grant yourself cluster-admin
privileges or be logged in as admin.

**Create instances of your solution**
You can apply the samples (examples) from the config/sample:

```sh
kubectl apply -k config/samples/
```

>**NOTE**: Ensure that the samples has default values to test it out.

For Kubernetes transport, `k8sOptions` follows the Federation schema: `namespace`
is the namespace on the remote cluster, while guest resources also specify the
local kubeconfig Secret (`secretName`) and its context (`contextName`). The host
sets `status.latestVersionId` on its `ResourceDiscovery`; the guest must copy
that same identifier to `spec.latestVersionId` on its `FederationAgreement`.
Because `status` is a subresource, set it separately, for example:

```sh
kubectl -n <namespace> patch resourcediscovery <name> --subresource=status \
  --type=merge -p '{"status":{"latestVersionId":"<version-id>","state":"AVAILABLE"}}'
```

For Kubernetes transport, create a dedicated guest identity on the host cluster:

```sh
kubectl --context <host-context> apply -f config/samples/sa-guest.yaml
```

This grants `guest-sa` access only to `FederationAgreement` and `ResourceDiscovery`
resources in the `host` namespace. Use credentials for this ServiceAccount in the
guest's kubeconfig Secret (`secretName`); the manifest does not create that
kubeconfig or Secret. Do not use an administrator kubeconfig for the guest
connection, since this Role cannot restrict permissions granted by other credentials.

### To Uninstall
**Delete the instances (CRs) from the cluster:**

```sh
kubectl delete -k config/samples/
```

**Delete the APIs(CRDs) from the cluster:**

```sh
make uninstall
```

**UnDeploy the controller from the cluster:**

```sh
make undeploy
```

## Project Distribution

Following the options to release and provide this solution to the users.

### By providing a bundle with all YAML files

1. Build the installer for the image built and published in the registry:

```sh
make build-installer IMG=<some-registry>/opg-ewbi-agreement-exchanger:tag
```

**NOTE:** The makefile target mentioned above generates an 'install.yaml'
file in the dist directory. This file contains all the resources built
with Kustomize, which are necessary to install this project without its
dependencies.

2. Using the installer

Users can just run 'kubectl apply -f <URL for YAML BUNDLE>' to install
the project, i.e.:

```sh
kubectl apply -f https://raw.githubusercontent.com/<org>/opg-ewbi-agreement-exchanger/<tag or branch>/dist/install.yaml
```

### By providing a Helm Chart

Regenerate the Helm chart and reapply the repository's customizations with:

```bash
bash hack/build-chart
```

This builds the installer, generates `dist/chart`, then applies the maintained
customizations in `hack/build-chart` (fullname override, resource names, and
namespace-qualified RBAC/policy names). Edit that patch script rather than the
generated files under `dist/chart`.

## Contributing

Please read [CONTRIBUTING.md](CONTRIBUTING.md) before opening a pull request. All PRs must follow conventional commits and the PR template.

**NOTE:** Run `make help` for more information on all potential `make` targets

More information can be found via the [Kubebuilder Documentation](https://book.kubebuilder.io/introduction.html)

## License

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

