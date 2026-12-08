// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import "net/http"

// OpsSpace descriptors: alert rules, service level objectives and
// notification channels. Evaluation and delivery remain server-side.

var alertRuleDescriptor = resourceDescriptor{
	TypeName:      "alert_rule",
	Description:   "An ObserveSpace threshold alert rule evaluated server-side against one metric signal.",
	ProjectScoped: true,
	Fields: []field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true},
		{Name: "display_name", Kind: stringField, Optional: true, Computed: true},
		{Name: "description", Kind: stringField, Optional: true},
		{Name: "signal", Kind: stringField, Required: true, Description: "Signal kind; currently `metric`."},
		{Name: "metric", Kind: stringField, Required: true, Description: "Metric name, for example `cpu_utilization` or `memory_utilization`."},
		{Name: "resource_uid", Kind: stringField, Optional: true, Computed: true, Description: "Restrict evaluation to one resource."},
		{Name: "comparator", Kind: stringField, Required: true, Description: "`>`, `>=`, `<`, or `<=`."},
		{Name: "threshold", Kind: floatField, Required: true},
		{Name: "recovery_threshold", Kind: floatField, Optional: true},
		{Name: "duration_seconds", Kind: intField, Optional: true, Computed: true, Description: "Breach duration from 60 seconds to 7 days."},
		{Name: "severity", Kind: stringField, Optional: true, Computed: true, Description: "`minor`, `major`, or `critical`."},
		{Name: "enabled", Kind: boolField, Optional: true, Computed: true},
		{Name: "evaluation_status", Kind: stringField, Computed: true},
	},
	CreatePath:   pathProjectResource("/observe/alert-rules"),
	ReadPath:     readProjectResource("/observe/alert-rules"),
	ListPath:     func(project string) string { return pathProjectResource("/observe/alert-rules")(project, nil) },
	UpdateMethod: http.MethodPatch,
	UpdatePath:   updateProjectResource("/observe/alert-rules"),
	DeletePath:   readProjectResource("/observe/alert-rules"),
	IDFields:     []string{"uid"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, alertRuleFields...)
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, alertRuleFields...)
	},
}

var alertRuleFields = []string{"name", "display_name", "description", "signal", "metric", "resource_uid", "comparator",
	"threshold", "recovery_threshold", "duration_seconds", "severity", "enabled"}

var sloDescriptor = resourceDescriptor{
	TypeName:      "slo",
	Description:   "An OpsSpace service level objective measured server-side over a rolling window.",
	ProjectScoped: true,
	Fields: []field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true},
		{Name: "display_name", Kind: stringField, Optional: true, Computed: true},
		{Name: "description", Kind: stringField, Optional: true},
		{Name: "indicator", Kind: stringField, Required: true, Description: "`availability`, `latency`, or `success_rate`."},
		{Name: "resource_uid", Kind: stringField, Optional: true},
		{Name: "objective_bps", Kind: intField, Required: true, Description: "Objective in basis points; 9990 means 99.90%."},
		{Name: "window_days", Kind: intField, Required: true},
		{Name: "measurement_status", Kind: stringField, Computed: true},
		{Name: "attainment_bps", Kind: intField, Computed: true},
	},
	CreatePath:   pathProjectResource("/ops/slos"),
	ReadPath:     readProjectResource("/ops/slos"),
	ListPath:     func(project string) string { return pathProjectResource("/ops/slos")(project, nil) },
	UpdateMethod: http.MethodPatch,
	UpdatePath:   updateProjectResource("/ops/slos"),
	DeletePath:   readProjectResource("/ops/slos"),
	IDFields:     []string{"uid"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, sloFields...)
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, sloFields...)
	},
}

var sloFields = []string{"name", "display_name", "description", "indicator", "resource_uid", "objective_bps", "window_days"}

var notificationChannelDescriptor = resourceDescriptor{
	TypeName:      "notification_channel",
	Description:   "An OpsSpace notification channel (Slack, Discord, or Telegram). Webhook URLs and bot tokens are write-only.",
	ProjectScoped: true,
	Fields: []field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true},
		{Name: "type", Kind: stringField, Required: true, Replace: true, Description: "`slack`, `discord`, or `telegram`."},
		{Name: "events", Kind: stringListField, Required: true, Description: "Application events: `deploy.started`, `deploy.succeeded`, `deploy.failed`, `container.started`, `container.stopped`, `container.died`, `container.oom`."},
		{Name: "enabled", Kind: boolField, Optional: true, Computed: true},
		{Name: "webhook_url", Kind: stringField, Optional: true, Sensitive: true, WriteOnly: true, Description: "Slack or Discord incoming webhook URL. Config-only."},
		{Name: "bot_token", Kind: stringField, Optional: true, Sensitive: true, WriteOnly: true, Description: "Telegram bot token. Config-only."},
		{Name: "chat_id", Kind: stringField, Optional: true, Description: "Telegram chat ID."},
	},
	CreatePath:   pathProjectResource("/notifications/channels"),
	ReadPath:     readProjectResource("/notifications/channels"),
	ListPath:     func(project string) string { return pathProjectResource("/notifications/channels")(project, nil) },
	UpdateMethod: http.MethodPatch,
	UpdatePath:   updateProjectResource("/notifications/channels"),
	DeletePath:   readProjectResource("/notifications/channels"),
	IDFields:     []string{"id"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "type", "events", "enabled", "webhook_url", "bot_token", "chat_id")
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "events", "enabled", "webhook_url", "bot_token", "chat_id")
	},
}
