# Migrating from v2 to v3

v3 is a new provider surface on the Balena `/v7` API. v2 used `/v6`. There is no `moved` support and no state migration. You remove the v2 resources from state and import them again.

## Steps

1. Record the `id` of each v2 resource, because the `import` blocks need these numeric ids. Run `terraform state list` to get the addresses. Then run `terraform state show <address>` for each address, and copy the `id` from the output. Do this step first, because `terraform state show` needs the v2 provider to read the v2 state.
2. Remove each v2 resource from state: `terraform state rm <address>`. This does not delete anything in Balena.
3. Change the provider constraint to `~> 3`. Then run `terraform init -upgrade` to install v3.
4. Rewrite the resources for v3. Add an `import` block for each one, with the `id` from step 1.
5. Run `terraform plan`. Check that it only imports the resources, and changes nothing in Balena. The one exception is the `null_fields` note below.
6. Run `terraform apply`. This records the imports in the state.
7. Run `terraform plan` again. It must show no changes.

The `import` blocks need Terraform 1.6 or later.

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
```

## Import examples

The `id` in an `import` block is the numeric row id that you recorded in step 1.

An application:

```hcl
data "balena_organization" "main" {
  filter = {
    handle = "my-organization"
  }
}

data "balena_device_type" "pi" {
  filter = {
    slug = "raspberrypi4-64"
  }
}

import {
  to = balena_application.fleet
  id = "1234567"
}

resource "balena_application" "fleet" {
  app_name            = "my-fleet"
  organization        = data.balena_organization.main.id
  is_for__device_type = data.balena_device_type.pi.id
}
```

An environment variable of that application. This snippet builds on the application snippet above, which declares `balena_application.fleet`:

```hcl
import {
  to = balena_application_environment_variable.log_level
  id = "7654321"
}

resource "balena_application_environment_variable" "log_level" {
  application = balena_application.fleet.id
  name        = "LOG_LEVEL"
  value       = "info"
}
```

A device by uuid. To adopt a row by another key, look it up with a data source and `filter`:

```hcl
data "balena_device" "existing" {
  filter = {
    uuid = "0123456789abcdef0123456789abcdef"
  }
}

import {
  to = balena_device.existing
  id = data.balena_device.existing.id
}

resource "balena_device" "existing" {
  device_name = "kitchen-sensor"
}
```

`balena_device` and `balena_api_key` are import only. Terraform cannot create them. Destroying a `balena_device` only removes it from state, with a warning. Device telemetry fields such as `os_version` are read-only.

## Resource types

| v2                                                                                                                           | v3                                                                                                                                             |
| ---------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| `balena_application`                                                                                                         | `balena_application`                                                                                                                           |
| `balena_application_config_var`                                                                                              | `balena_application_config_variable`                                                                                                           |
| `balena_application_env_var`                                                                                                 | `balena_application_environment_variable`                                                                                                      |
| `balena_application_service_env_var`                                                                                         | `balena_service_environment_variable`                                                                                                          |
| `balena_application_tag`                                                                                                     | `balena_application_tag`                                                                                                                       |
| `balena_device`                                                                                                              | `balena_device` (import only)                                                                                                                  |
| `balena_device_config_var`                                                                                                   | `balena_device_config_variable`                                                                                                                |
| `balena_device_env_var`                                                                                                      | `balena_device_environment_variable`                                                                                                           |
| `balena_device_service_env_var`                                                                                              | `balena_device_service_environment_variable`                                                                                                   |
| `balena_device_tag`                                                                                                          | `balena_device_tag`                                                                                                                            |
| `balena_image_env_var`                                                                                                       | `balena_image_environment_variable`                                                                                                            |
| `balena_organization`                                                                                                        | `balena_organization`                                                                                                                          |
| `balena_release_tag`                                                                                                         | `balena_release_tag`                                                                                                                           |
| `balena_service_label`                                                                                                       | `balena_service_label`                                                                                                                         |
| `balena_ssh_key`                                                                                                             | `balena_user_public_key`                                                                                                                       |
| `balena_application_profile`, `balena_application_profile_catalog`, `balena_device_profile_override`, `balena_image_profile` | None. They are not in the v7 model. If Balena adds them to the model in `balena-sdk`, the model refresh adds them in a later provider release. |

Attribute names are the API field names in lower case. A reserved word gets the suffix `_field`. The generated docs in [`docs/`](docs/) list every attribute.

## Data sources

All v2 data sources exist in v3: `application`, `device`, `organization`, `release`, `release_image`, `service` and `service_install`. They take new arguments. Set one of `id`, `filter` or `odata_filter`. `filter` is a map of field names to values. `odata_filter` is a raw OData `$filter` expression. You can also set `select` to limit the fields that the data source reads.

## After an import

If a resource sets `null_fields`, the first plan after the import shows one update for those fields. An import cannot read `null_fields`, so the apply sends each listed field as null, and the API sets it to null in Balena. A field that is already null does not change. Before you apply, check that every listed field should be null.
