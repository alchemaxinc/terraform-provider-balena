# This example is generated from the Balena model.
data "balena_application" "application" {
  id = 1
}

data "balena_application" "on__application" {
  id = 1
}

resource "balena_application_profile" "example" {
  application             = data.balena_application.application.id
  activates__profile_name = "example"
  on__application         = data.balena_application.on__application.id
}
