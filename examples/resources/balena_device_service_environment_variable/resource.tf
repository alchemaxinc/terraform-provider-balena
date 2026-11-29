# This example is generated from the Balena model.
data "balena_service_install" "service_install" {
  id = 1
}

resource "balena_device_service_environment_variable" "example" {
  service_install = data.balena_service_install.service_install.id
  name            = "example"
  value           = "example"
}
