# This example is generated from the Balena model.
data "balena_user__has_direct_access_to__application" "example" {
  filter = {
    user = "1"
  }
}
