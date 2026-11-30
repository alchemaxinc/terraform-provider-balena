# This example is generated from the Balena model.
data "balena_release" "release" {
  id = 1
}

resource "balena_release_asset" "example" {
  release   = data.balena_release.release.id
  asset_key = "example"
}
