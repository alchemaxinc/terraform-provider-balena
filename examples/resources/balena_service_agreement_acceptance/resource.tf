# This example is generated from the Balena model.
data "balena_organization" "organization" {
  id = 1
}

data "balena_service_agreement" "accepted__service_agreement" {
  id = 1
}

resource "balena_service_agreement_acceptance" "example" {
  organization                = data.balena_organization.organization.id
  accepted__service_agreement = data.balena_service_agreement.accepted__service_agreement.id
}
