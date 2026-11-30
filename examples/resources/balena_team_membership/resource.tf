# This example is generated from the Balena model.
data "balena_user" "user" {
  id = 1
}

data "balena_team" "is_member_of__team" {
  id = 1
}

resource "balena_team_membership" "example" {
  user               = data.balena_user.user.id
  is_member_of__team = data.balena_team.is_member_of__team.id
}
