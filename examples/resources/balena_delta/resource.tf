# This example is generated from the Balena model.
data "balena_image" "produces__image" {
  id = 1
}

resource "balena_delta" "example" {
  created_at       = "2026-01-01T00:00:00Z"
  produces__image  = data.balena_image.produces__image.id
  version          = 1
  status           = "example"
  update_timestamp = "2026-01-01T00:00:00Z"
}
