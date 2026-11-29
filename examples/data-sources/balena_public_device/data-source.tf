# This example is generated from the Balena model.
data "balena_public_device" "example" {
  filter = {
    is_of__device_type = "1"
  }
}
