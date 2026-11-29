# This example is generated from the Balena model.
data "balena_device" "device" {
  id = 1
}

data "balena_service" "installs__service" {
  id = 1
}

resource "balena_service_install" "example" {
  device            = data.balena_device.device.id
  installs__service = data.balena_service.installs__service.id
}
