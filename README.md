# opg-ewbi-agreement-exchanger

The Agreement Exchanger is a Katalis component for the pre-federation phase, where Guest and Host partners establish a federation agreement.

## Description

This Kubernetes operator manages federation agreements and resource discovery between Guest and Host partners. It provides the resources and reconciliation needed to agree on a contract before a federation begins.

## Structure

- `api/`: API definitions.
- `cmd/`: application entry point.
- `config/`: Kubernetes configuration and resources.
- `dist/`: deployment artifacts, including the Helm chart.
- `hack/`: development helpers.
- `internal/`: application implementation.
- `test/`: automated tests.

## Deployment

> **Note:** For *local test deployments*, follow the guide in [DEPLOYMENT.md](DEPLOYMENT.md). 

## Funding and Support

This open source project is part of activities carried out within the Important Project of Common European Interest on Next Generation Cloud Infrastructure and Services (IPCEI-CIS), an EU initiative to build a sovereign, interoperable and energy-efficient cloud-to-edge infrastructure in Europe.

<p align="center">
  <img src="assets/eu-funded-nextgenerationeu.png" alt="EU funding logo" width="300" />
</p>

## Contributing

Please read [CONTRIBUTING.md](CONTRIBUTING.md) before submitting a pull request. The project follows Conventional Commits and requires a completed pull request template.

## License

Licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE) for details.
