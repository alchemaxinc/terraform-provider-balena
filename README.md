# Terraform Provider for Balena Cloud

[![Semantic Versioning and Release](https://github.com/alchemaxinc/terraform-provider-balena/actions/workflows/semantic-release.yml/badge.svg)](https://github.com/alchemaxinc/terraform-provider-balena/actions/workflows/semantic-release.yml)

This Terraform provider manages [Balena Cloud](https://balena.io) objects, for example fleets, devices, environment
variables and tags. It reflects the [Balena API](https://docs.balena.io/reference/api/resources).

The [provider documentation](https://registry.terraform.io/providers/alchemaxinc/balena/latest/docs) lists every
resource and data source, and explains their names.

## Authentication

1. Create an API token in the [Balena Cloud dashboard](https://dashboard.balena-cloud.com/preferences/access-tokens).
2. Set the token in the `BALENA_API_TOKEN` environment variable:

```shell
export BALENA_API_TOKEN="your_balena_api_token"
```

## Configuration

The provider needs Terraform 1.6 or later.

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

The provider retries a request after a transport error or a 409, 429, 500, 502, 503 or 504 response:

- A `POST` request retries only after a 409 or 429 response. The API can already have created the object.
- If `Retry-After` asks for a wait of more than 10 minutes, the request fails immediately.

### Other Balena APIs

The tests use only Balena Cloud. You can set `api_url` to another Balena API, for example openBalena. The provider
still uses the model of Balena Cloud. If the API returns 401 for a field in a read, the provider sets that field to
null and shows a warning.

## Upgrading from v2

v3 is not compatible with v2. See [MIGRATION.md](MIGRATION.md).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md).

## Balena MCP

For a Balena MCP client, see [mcp-balena](https://github.com/kieksme/mcp-balena) from [kieks.me](https://kieks.me/).

## License

[MIT](LICENSE)
