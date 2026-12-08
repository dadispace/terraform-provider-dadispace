resource "dadispace_volume_snapshot" "before_upgrade" {
  project_id   = var.project_id
  volume_id    = var.volume_id # for example dadispace_block_volume.data.id
  name         = "before-upgrade"
  display_name = "Before application upgrade"

  lifecycle {
    prevent_destroy = true
  }
}
