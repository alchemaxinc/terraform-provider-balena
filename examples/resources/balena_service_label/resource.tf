# This example is generated from the Balena model.
data "balena_service" "service" {
  id = 1
}

resource "balena_service_label" "example" {
  service    = data.balena_service.service.id
  label_name = "example"
  value      = "example"
}
