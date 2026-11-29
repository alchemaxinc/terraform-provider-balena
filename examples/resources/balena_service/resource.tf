# This example is generated from the Balena model.
data "balena_application" "application" {
  id = 1
}

resource "balena_service" "example" {
  application  = data.balena_application.application.id
  service_name = "example"
}
