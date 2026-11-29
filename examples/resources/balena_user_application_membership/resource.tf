# This example is generated from the Balena model.
data "balena_user" "user" {
  id = 1
}

data "balena_application" "is_member_of__application" {
  id = 1
}

data "balena_application_membership_role" "application_membership_role" {
  id = 1
}

resource "balena_user_application_membership" "example" {
  user                        = data.balena_user.user.id
  is_member_of__application   = data.balena_application.is_member_of__application.id
  application_membership_role = data.balena_application_membership_role.application_membership_role.id
}
