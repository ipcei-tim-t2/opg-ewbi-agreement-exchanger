# OPG EWBI Agreement Exchanger

The OPG EWBI Agreement Exchanger manages the pre-federation phase within Katalis. It facilitates partner discovery and, where applicable, the negotiation of policy rules, enabling the Guest to participate in defining the terms of federation rather than merely accepting conditions set by the Host.

See the [architecture guide](docs/architecture.md) for the resource model and reconciliation flow.

## Structure

- `api/`: API definitions.
- `cmd/`: application entry point.
- `config/`: Kubernetes configuration and resources.
- `dist/`: generated deployment artifacts, including the Helm chart.
- `docs/`: deployment instructions and architecture documentation.
- `hack/`: development helpers.
- `internal/`: application implementation.
- `test/`: automated tests.

## Deployment

For prerequisites, chart generation, and a local KinD test deployment, see the [deployment guide](docs/deployment.md).

## Funding and Support

This open source project is part of activities carried out within the Important Project of Common European Interest on Next Generation Cloud Infrastructure and Services (IPCEI-CIS), an EU initiative to build a sovereign, interoperable and energy-efficient cloud-to-edge infrastructure in Europe.

<p align="center">
  <img src="assets/eu-funded-nextgenerationeu.png" alt="EU funding logo" width="300" />
</p>

## Contributing

Please read [CONTRIBUTING.md](CONTRIBUTING.md) before submitting a pull request. The project follows Conventional Commits and requires a completed pull request template.

## License

Licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE) for details.
