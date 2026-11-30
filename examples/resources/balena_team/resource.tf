# This example is generated from the Balena model.
data "balena_organization" "belongs_to__organization" {
  id = 1
}

resource "balena_team" "example" {
  belongs_to__organization = data.balena_organization.belongs_to__organization.id
  name                     = "example"
}
