# This example is generated from the Balena model.
data "balena_release" "release" {
  id = 1
}

resource "balena_release_tag" "example" {
  release = data.balena_release.release.id
  tag_key = "example"
  value   = "example"
}
