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
