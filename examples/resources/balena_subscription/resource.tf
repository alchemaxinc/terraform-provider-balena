# This example is generated from the Balena model.
data "balena_plan" "is_for__plan" {
  id = 1
}

data "balena_organization" "is_for__organization" {
  id = 1
}

resource "balena_subscription" "example" {
  is_for__plan         = data.balena_plan.is_for__plan.id
  is_for__organization = data.balena_organization.is_for__organization.id
  billing_cycle        = "example"
  starts_on__date      = "2026-01-01T00:00:00Z"
  discount_percentage  = 1.5
  origin               = "example"
}
