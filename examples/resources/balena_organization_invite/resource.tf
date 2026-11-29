# This example is generated from the Balena model.
data "balena_invitee" "invitee" {
  id = 1
}

data "balena_organization" "is_invited_to__organization" {
  id = 1
}

data "balena_organization_membership_role" "organization_membership_role" {
  id = 1
}

resource "balena_organization_invite" "example" {
  invitee                      = data.balena_invitee.invitee.id
  is_invited_to__organization  = data.balena_organization.is_invited_to__organization.id
  organization_membership_role = data.balena_organization_membership_role.organization_membership_role.id
}
