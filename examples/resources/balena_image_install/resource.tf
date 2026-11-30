# This example is generated from the Balena model.
data "balena_device" "device" {
  id = 1
}

data "balena_image" "installs__image" {
  id = 1
}

data "balena_release" "is_provided_by__release" {
  id = 1
}

resource "balena_image_install" "example" {
  device                  = data.balena_device.device.id
  installs__image         = data.balena_image.installs__image.id
  install_date            = "2026-01-01T00:00:00Z"
  status                  = "example"
  is_provided_by__release = data.balena_release.is_provided_by__release.id
}
