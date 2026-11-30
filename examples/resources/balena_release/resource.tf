# This example is generated from the Balena model.
data "balena_application" "belongs_to__application" {
  id = 1
}

resource "balena_release" "example" {
  belongs_to__application = data.balena_application.belongs_to__application.id
  commit                  = "example"
  composition             = jsonencode({})
  status                  = "example"
  source                  = "example"
  is_invalidated          = true
  start_timestamp         = "2026-01-01T00:00:00Z"
  update_timestamp        = "2026-01-01T00:00:00Z"
  is_passing_tests        = true
  is_final                = true
  semver                  = "example"
  semver_major            = 1
  semver_minor            = 1
  semver_patch            = 1
  semver_prerelease       = "example"
  semver_build            = "example"
  variant                 = "example"
}
