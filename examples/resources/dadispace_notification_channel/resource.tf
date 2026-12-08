resource "dadispace_notification_channel" "oncall" {
  project_id  = var.project_id
  name        = "oncall"
  type        = "slack"
  events      = ["deploy.failed", "container.died", "container.oom"]
  webhook_url = var.slack_webhook_url
}
