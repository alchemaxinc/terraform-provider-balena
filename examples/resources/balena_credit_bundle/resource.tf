# This example is generated from the Balena model.
data "balena_feature" "is_for__feature" {
  id = 1
}

data "balena_organization" "belongs_to__organization" {
  id = 1
}

resource "balena_credit_bundle" "example" {
  is_for__feature          = data.balena_feature.is_for__feature.id
  belongs_to__organization = data.balena_organization.belongs_to__organization.id
  original_quantity        = 1
}
