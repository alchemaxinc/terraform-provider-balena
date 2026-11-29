# This example is generated from the Balena model.
resource "balena_organization" "example" {
  name                    = "example"
  handle                  = "example"
  is_enforcing_saml_login = true
}
