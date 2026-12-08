# Self-hosted runner registration. Enroll the host with the one-time token
# from `dadictl devops runner token <id>`; the token never enters state.
resource "dadispace_runner" "build" {
  project_id  = var.project_id
  name        = "build-linux-amd64"
  labels      = ["linux", "amd64", "docker"]
  concurrency = 2
}
