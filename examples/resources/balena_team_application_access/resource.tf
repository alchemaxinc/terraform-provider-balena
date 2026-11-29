# This example is generated from the Balena model.
data "balena_team" "team" {
  id = 1
}

data "balena_application" "grants_access_to__application" {
  id = 1
}

data "balena_application_membership_role" "application_membership_role" {
  id = 1
}

resource "balena_team_application_access" "example" {
  team                          = data.balena_team.team.id
  grants_access_to__application = data.balena_application.grants_access_to__application.id
  application_membership_role   = data.balena_application_membership_role.application_membership_role.id
}
