# This example is generated from the Balena model.
data "balena_user" "user" {
  id = 1
}

data "balena_organization" "is_member_of__organization" {
  id = 1
}

data "balena_organization_membership_role" "organization_membership_role" {
  id = 1
}

resource "balena_organization_membership" "example" {
  user                         = data.balena_user.user.id
  is_member_of__organization   = data.balena_organization.is_member_of__organization.id
  organization_membership_role = data.balena_organization_membership_role.organization_membership_role.id
}
