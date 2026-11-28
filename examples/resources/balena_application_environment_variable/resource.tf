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

resource "balena_application" "fleet" {
  app_name            = "my-fleet"
  organization        = data.balena_organization.main.id
  is_for__device_type = data.balena_device_type.pi.id
}

resource "balena_application_environment_variable" "log_level" {
  application = balena_application.fleet.id
  name        = "LOG_LEVEL"
  value       = "info"
}
