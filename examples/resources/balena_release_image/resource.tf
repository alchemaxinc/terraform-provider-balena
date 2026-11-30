# This example is generated from the Balena model.
data "balena_image" "image" {
  id = 1
}

data "balena_release" "is_part_of__release" {
  id = 1
}

resource "balena_release_image" "example" {
  image               = data.balena_image.image.id
  is_part_of__release = data.balena_release.is_part_of__release.id
}
