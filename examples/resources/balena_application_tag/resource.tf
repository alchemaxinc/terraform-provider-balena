# This example is generated from the Balena model.
data "balena_application" "application" {
  id = 1
}

resource "balena_application_tag" "example" {
  application = data.balena_application.application.id
  tag_key     = "example"
  value       = "example"
}
