# This example is generated from the Balena model.
data "balena_social_service_account" "example" {
  filter = {
    belongs_to__user = "1"
  }
}
