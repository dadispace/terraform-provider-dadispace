resource "dadispace_slo" "api_availability" {
  project_id    = var.project_id
  name          = "api-availability"
  indicator     = "availability"
  resource_uid  = var.application_id
  objective_bps = 9990 # 99.90%
  window_days   = 30
}
