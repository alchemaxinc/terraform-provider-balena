# This example is generated from the Balena model.
data "balena_organization" "organization" {
  id = 1
}

data "balena_identity_provider" "is_authorized_by__identity_provider" {
  id = 1
}

resource "balena_identity_provider_membership" "example" {
  organization                        = data.balena_organization.organization.id
  is_authorized_by__identity_provider = data.balena_identity_provider.is_authorized_by__identity_provider.id
}
