# This example is generated from the Balena model.
data "balena_organization" "organization" {
  id = 1
}

data "balena_feature" "owns_credit_notification_for__feature" {
  id = 1
}

resource "balena_organization_credit_notification" "example" {
  organization                          = data.balena_organization.organization.id
  owns_credit_notification_for__feature = data.balena_feature.owns_credit_notification_for__feature.id
  is_sent_when_below__threshold         = 1
}
