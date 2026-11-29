# Terraform Provider for Balena Cloud

[![Semantic Versioning and Release](https://github.com/alchemaxinc/terraform-provider-balena/actions/workflows/semantic-release.yml/badge.svg)](https://github.com/alchemaxinc/terraform-provider-balena/actions/workflows/semantic-release.yml)

A Terraform provider for managing [Balena Cloud](https://balena.io) resources — fleets, environment variables, SSH keys, tags, and more.

This provider is a reflection of the [Balena API](https://docs.balena.io/reference/api/resources).

## Authentication

The provider requires a Balena Cloud API token. You can create one in the [Balena Cloud dashboard](https://dashboard.balena-cloud.com/preferences/access-tokens).

Set the token via the environment variable:

```shell
export BALENA_API_TOKEN="your_balena_api_token"
```

## Provider Configuration

```hcl
terraform {
  required_version = ">= 1.6"

  required_providers {
    balena = {
      source  = "alchemaxinc/balena"
      version = "~> 2"
    }
  }
}

provider "balena" {
  # api_token is read from BALENA_API_TOKEN env var if not set here
  # api_url defaults to https://api.balena-cloud.com
}
```

| Attribute              | Environment variable          | Default                        |
| ---------------------- | ----------------------------- | ------------------------------ |
| `api_token`            | `BALENA_API_TOKEN`            | none                           |
| `api_url`              | `BALENA_API_URL`              | `https://api.balena-cloud.com` |
| `http_timeout_seconds` | `BALENA_HTTP_TIMEOUT_SECONDS` | `60`                           |
| `max_retries`          | `BALENA_MAX_RETRIES`          | `5`                            |

`max_retries` applies to 409, 429 and 5xx responses and to transport errors. A `POST` request retries only on 409 and 429.

The provider needs Terraform 1.6 or later, because the examples use `import` blocks with expressions.

### Targets for `api_url`

The provider talks to the `/v7` API root. Only Balena Cloud is tested. You can set `api_url` to another Balena API, for example openBalena. The model is the model of Balena Cloud. If the target rejects a field, the provider leaves that field out of reads, sets it to null and reports it in a warning.

## Resources & Data Sources

The provider builds its resources and data sources at start-up from an embedded model of the Balena v7 API. It has a data source for each entity, and a resource for each entity that has an id and a writable field. See the [`docs/`](docs/) directory for the generated schema documentation. The [`examples/`](examples/) directory has examples for the provider, `balena_application`, `balena_application_environment_variable` and `balena_device`.

## Upgrading from v2

v3 has no compatibility with v2. See [MIGRATION.md](MIGRATION.md).

## Repository Layout

- `internal/model/` loads and validates the embedded model: `data/v7.json`, the overlay, the schema versions and the conformance baseline. It also classifies model changes.
- `internal/pine/` is the HTTP client for the Balena Pine (OData) API. It handles retries, filters and errors. `pinetest` is a fake Pine server for unit tests.
- `internal/provider/` is the provider, with one generic resource and one generic data source. Their schemas come from the model.
- `tools/model/` is the TypeScript adapter that dumps the types of `balena-sdk` to `internal/model/data/v7.json`.
- `tools/modelcompat/` is the CLI that classifies a model change as `none`, `additive` or `breaking`, and bumps the schema versions.
- `docs/` holds the generated provider documentation. Do not edit it by hand. Regenerate it with `make docs`.
- `examples/` holds the Terraform examples.

## How the Model Is Refreshed

A daily workflow dumps the latest `balena-sdk`, validates the result and compares it with `main`.

- An additive change opens one pull request, `feat: update Balena v7 model`. It merges by itself after the required checks pass. It makes a minor release.
- A breaking change opens `feat!: update Balena v7 model`. Auto-merge is off. A person reviews and merges it. It makes a major release.
- If the schema does not change, there is no pull request.
- If `balena-sdk` has a v8 model, the `api-version` job fails and notifies the owner.

A weekly workflow checks the model against the live API. Drift fails the run.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for development setup, build commands, and release process.

## Looking for a Balena MCP provider?

Check out the [Balena MCP client](https://github.com/kieksme/mcp-balena) from 👉[kieks.me](https://kieks.me/).

## License

[MIT](LICENSE)
