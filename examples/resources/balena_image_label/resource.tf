# This example is generated from the Balena model.
data "balena_release_image" "release_image" {
  id = 1
}

resource "balena_image_label" "example" {
  release_image = data.balena_release_image.release_image.id
  label_name    = "example"
  value         = "example"
}
