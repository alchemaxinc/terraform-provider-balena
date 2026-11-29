# This example is generated from the Balena model.
data "balena_service" "is_a_build_of__service" {
  id = 1
}

resource "balena_image" "example" {
  start_timestamp              = "2026-01-01T00:00:00Z"
  is_a_build_of__service       = data.balena_service.is_a_build_of__service.id
  is_stored_at__image_location = "example"
  status                       = "example"
}
