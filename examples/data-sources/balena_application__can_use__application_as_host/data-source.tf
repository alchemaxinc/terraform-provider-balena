# This example is generated from the Balena model.
data "balena_application__can_use__application_as_host" "example" {
  filter = {
    application = "1"
  }
}
