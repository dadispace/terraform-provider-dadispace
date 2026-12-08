# Projects are global and own their Environments; resources choose a region.
resource "dadispace_project" "shop" {
  name         = "shop"
  display_name = "Shop"
  # A new Project prepares its network foundation in one initial region.
  create_default_network = true
  initial_network_region = "eu-central-1"
}

resource "dadispace_environment" "staging" {
  project_id = dadispace_project.shop.id
  name       = "staging"
  type       = "staging"
  rank       = 10
}

resource "dadispace_environment" "production" {
  project_id         = dadispace_project.shop.id
  name               = "production"
  type               = "production"
  rank               = 20
  required_approvals = 1
}
