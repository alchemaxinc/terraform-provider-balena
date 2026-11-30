# This example is generated from the Balena model.
data "balena_user" "belongs_to__user" {
  id = 1
}

data "balena_oauth_application" "is_for__oauth_application" {
  id = 1
}

resource "balena_oauth_application_authorization" "example" {
  belongs_to__user          = data.balena_user.belongs_to__user.id
  is_for__oauth_application = data.balena_oauth_application.is_for__oauth_application.id
}
