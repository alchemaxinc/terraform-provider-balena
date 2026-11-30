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
      version = "~> 3"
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

`max_retries` applies to 409, 429, 500, 502, 503 and 504 responses and to transport errors. A `POST` request retries only on 409 and 429, because the API may already have created the row. If the API asks for a wait of more than 10 minutes in `Retry-After`, the request fails at once.

The provider needs Terraform 1.6 or later, because the examples use `import` blocks with expressions.

### Targets for `api_url`

The provider talks to the API version of its embedded model, which `source.apiVersion` in `internal/model/data/model.json` names. Only Balena Cloud is tested. You can set `api_url` to another Balena API, for example openBalena. The model is the model of Balena Cloud. If the target answers 401 to a field in a read, as Pine does for a field it does not have, the provider leaves that field out of reads, sets it to null and reports it in a warning. Other errors fail the read.

## Resources & Data Sources

The provider builds its resources and data sources at start-up from an embedded model of the Balena API. It has a data source for each entity, and a resource for each entity that has an id and a writable field. See the [`docs/`](docs/) directory for the generated schema documentation. The [`examples/`](examples/) directory has an example for every resource and data source. `make docs` generates them from the model, except the examples for the provider, `balena_application`, `balena_application_environment_variable` and `balena_device`, which are written by hand.

### Names

The names are Balena's, not the provider's. Balena's API is built by [Pine](https://github.com/balena-io/pinejs) from a data model written in SBVR, a form of plain English, and Pine names each relationship after its sentence, with `__` between the verb and the terms: "application is for device type" becomes the field `is_for__device_type`. Each attribute has the name of its field in the [Balena API](https://docs.balena.io/reference/api/resources), in lower case, so `includes__SLA` becomes `includes__sla`. A field named after a word that Terraform reserves, such as `provider` or `count`, or that the provider uses for its own arguments (`filter`, `odata_filter`, `select` and `null_fields`), gets `_field` added, such as `provider_field`. Each resource and data source is named after the entity's name without `__` where Balena has one, so `application__has__env_var_name` becomes `balena_application_environment_variable`. The provider renames nothing by hand, so a field that Balena adds needs no change here.

## Upgrading from v2

v3 has no compatibility with v2. See [MIGRATION.md](MIGRATION.md).

## Repository Layout

- `internal/model/` loads and validates the embedded model and its overlay. [`internal/model/data/`](internal/model/data/README.md) says which of its files are generated.
- `internal/pine/` is the client for the Balena Pine (OData) API, built on resty. It holds the retry rules and the filter encoding, and keeps filter values out of errors. `pinetest` is a fake Pine server for unit tests.
- `internal/provider/` is the provider, with one generic resource and one generic data source. Their schemas come from the model.
- `tools/model/` is the TypeScript adapter that dumps the newest API model of `balena-sdk` to `internal/model/data/model.json`.
- `tools/modelcompat/` is the CLI that decides the release of a model change, writes the text of the model pull request and raises the schema version.
- `tools/examples/` writes the generated examples.
- `docs/` holds the generated provider documentation. Do not edit it by hand. Regenerate it with `make docs`.
- `examples/` holds the Terraform examples. `make docs` generates most of them.

## How the Model Is Refreshed

A daily workflow dumps the newest API model of the latest `balena-sdk`, validates it and compares it with `main`.

- If only the `balena-sdk` version changed, there is no pull request.
- If the entities changed, it opens `feat: update the Balena API model`. The pull request lists the added and removed fields, and says whether each new field is sensitive. It merges by itself after the required checks pass, and makes a minor release.
- If the API version changed, for example from v7 to v8, it opens `feat!: update the Balena API model`. Auto-merge is off. A person merges it, and it makes a major release.
- While a model pull request is open, the workflow opens no other one.

A weekly workflow checks the model against the live API. Drift fails the run. When the key can see new sets, the workflow opens a pull request that adds them to the baseline and merges by itself.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for development setup, build commands, and release process.

## Looking for a Balena MCP provider?

Check out the [Balena MCP client](https://github.com/kieksme/mcp-balena) from 👉[kieks.me](https://kieks.me/).

## License

[MIT](LICENSE)
