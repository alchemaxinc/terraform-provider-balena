# This example is generated from the Balena model.
data "balena_service" "service" {
  id = 1
}

resource "balena_service_environment_variable" "example" {
  service = data.balena_service.service.id
  name    = "example"
  value   = "example"
}
