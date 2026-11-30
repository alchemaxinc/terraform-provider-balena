# This example is generated from the Balena model.
data "balena_device" "device" {
  id = 1
}

resource "balena_device_config_variable" "example" {
  device = data.balena_device.device.id
  name   = "example"
  value  = "example"
}
