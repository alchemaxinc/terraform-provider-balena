# This example is generated from the Balena model.
data "balena_device" "device" {
  id = 1
}

data "balena_application" "on__application" {
  id = 1
}

resource "balena_device_profile_override" "example" {
  device                  = data.balena_device.device.id
  overrides__profile_name = "example"
  on__application         = data.balena_application.on__application.id
  is_active               = true
}
