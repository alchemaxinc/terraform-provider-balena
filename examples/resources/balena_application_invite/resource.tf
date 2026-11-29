# This example is generated from the Balena model.
data "balena_invitee" "invitee" {
  id = 1
}

data "balena_application" "is_invited_to__application" {
  id = 1
}

data "balena_application_membership_role" "application_membership_role" {
  id = 1
}

resource "balena_application_invite" "example" {
  invitee                     = data.balena_invitee.invitee.id
  is_invited_to__application  = data.balena_application.is_invited_to__application.id
  application_membership_role = data.balena_application_membership_role.application_membership_role.id
}
