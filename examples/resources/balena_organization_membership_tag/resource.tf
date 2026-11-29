# This example is generated from the Balena model.
data "balena_organization_membership" "organization_membership" {
  id = 1
}

resource "balena_organization_membership_tag" "example" {
  organization_membership = data.balena_organization_membership.organization_membership.id
  tag_key                 = "example"
  value                   = "example"
}
