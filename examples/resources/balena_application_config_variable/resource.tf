# This example is generated from the Balena model.
data "balena_application" "application" {
  id = 1
}

resource "balena_application_config_variable" "example" {
  application = data.balena_application.application.id
  name        = "example"
  value       = "example"
}
