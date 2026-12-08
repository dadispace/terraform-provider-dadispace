resource "dadispace_alert_rule" "web_cpu" {
  project_id         = var.project_id
  name               = "web-cpu-high"
  signal             = "metric"
  metric             = "cpu_utilization"
  resource_uid       = var.compute_instance_id
  comparator         = ">"
  threshold          = 85
  recovery_threshold = 70
  duration_seconds   = 300
  severity           = "major"
}
