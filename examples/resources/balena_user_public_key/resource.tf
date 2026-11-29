# This example is generated from the Balena model.
data "balena_user" "user" {
  id = 1
}

resource "balena_user_public_key" "example" {
  user       = data.balena_user.user.id
  public_key = "example"
  title      = "example"
}
