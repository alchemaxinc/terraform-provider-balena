# This example is generated from the Balena model.
data "balena_release_image" "release_image" {
  id = 1
}

resource "balena_image_environment_variable" "example" {
  release_image = data.balena_release_image.release_image.id
  name          = "example"
  value         = "example"
}
