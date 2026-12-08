// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
	"gopkg.in/yaml.v3"
)

const autoscalingAPIVersion = "cloud.dadispace.com/v1"

func declarativeDescriptor(typeName, description, kind string, fields []field) resourceDescriptor {
	return resourceDescriptor{
		TypeName: typeName, Description: description, ProjectScoped: true, Fields: fields,
		CreatePath: func(project string, _ map[string]any) string { return client.ProjectPath(project) + "/apply" },
		ReadPath: func(project, name string) string {
			query := url.Values{"kind": {kind}, "name": {name}, "mode": {"current"}}
			return client.ProjectPath(project) + "/apply/export?" + query.Encode()
		},
		UpdateMethod: http.MethodPost,
		UpdatePath:   func(project, _ string, _ map[string]any) string { return client.ProjectPath(project) + "/apply" },
		IDFields:     []string{"manifest_sha256"},
		CanonicalID: func(_ string, values map[string]any) (string, error) {
			name := strings.TrimSpace(asString(values["name"]))
			if name == "" {
				return "", errors.New("portable resource name is required")
			}
			return name, nil
		},
		CreateBody: func(values map[string]any) (map[string]any, error) {
			return declarativeMutationBody(kind, values, false)
		},
		PrepareCreate: func(ctx context.Context, api *configuredClient, body map[string]any) (map[string]any, error) {
			return planDeclarativeMutation(ctx, api, body)
		},
		UpdateBody: func(values map[string]any) (map[string]any, error) {
			return declarativeMutationBody(kind, values, false)
		},
		PrepareUpdate: func(ctx context.Context, api *configuredClient, project, _ string, body map[string]any) (map[string]any, error) {
			body["_project"] = project
			return planDeclarativeMutation(ctx, api, body)
		},
		ValidateResponse: validateDeclarativeApplyResponse,
		ReadTransform:    declarativeExportState,
		DeleteStateHook: func(ctx context.Context, api *configuredClient, project, _ string, values map[string]any, key string) error {
			body, err := declarativeMutationBody(kind, values, true)
			if err != nil {
				return err
			}
			body["_project"] = project
			planned, err := planDeclarativeMutation(ctx, api, body)
			if err != nil {
				return err
			}
			result := map[string]any{}
			if err := api.Do(ctx, http.MethodPost, client.ProjectPath(project)+"/apply", planned, key, &result); err != nil {
				return err
			}
			return validateDeclarativeApplyResponse(result)
		},
	}
}

var computeLaunchTemplateDescriptor = declarativeDescriptor(
	"compute_launch_template", "An immutable reusable ComputeSpace launch template.", "ComputeLaunchTemplate",
	[]field{projectField(),
		{Name: "name", Kind: stringField, Required: true, Replace: true},
		{Name: "display_name", Kind: stringField, Optional: true, Replace: true},
		{Name: "region", Kind: stringField, Required: true, Replace: true},
		{Name: "zone", Kind: stringField, Optional: true, Replace: true},
		{Name: "machine_type", Kind: stringField, Required: true, Replace: true},
		{Name: "image", Kind: stringField, Required: true, Replace: true},
		{Name: "ssh_key", Kind: stringField, Optional: true, Replace: true},
		{Name: "network", Kind: stringField, Optional: true, Replace: true},
		{Name: "subnet", Kind: stringField, Optional: true, Replace: true},
		{Name: "security_groups", Kind: stringListField, Optional: true, Replace: true},
		{Name: "root_disk_mib", Kind: intField, Required: true, Replace: true},
		{Name: "public_endpoint", Kind: boolField, Optional: true, Replace: true},
		{Name: "user_data", Kind: stringField, Optional: true, Sensitive: true, WriteOnly: true, Replace: true},
		{Name: "labels", Kind: stringMapField, Optional: true, Replace: true},
		{Name: "deletion_protection", Kind: boolField, Optional: true, Replace: true}},
)

var computeInstanceGroupDescriptor = declarativeDescriptor(
	"compute_instance_group", "A horizontally scalable group of replaceable ComputeSpace instances.", "ComputeInstanceGroup",
	[]field{projectField(),
		{Name: "name", Kind: stringField, Required: true, Replace: true},
		{Name: "display_name", Kind: stringField, Optional: true, Replace: true},
		{Name: "launch_template", Kind: stringField, Required: true, Replace: true},
		{Name: "min_size", Kind: intField, Required: true, Replace: true},
		{Name: "max_size", Kind: intField, Required: true, Replace: true},
		{Name: "desired_size", Kind: intField, Required: true, Replace: true},
		{Name: "labels", Kind: stringMapField, Optional: true, Replace: true},
		{Name: "deletion_protection", Kind: boolField, Optional: true, Replace: true}},
)

var autoscalingPolicyDescriptor = declarativeDescriptor(
	"autoscaling_policy", "A generation-fenced target-tracking autoscaling policy.", "AutoscalingPolicy",
	[]field{projectField(),
		{Name: "name", Kind: stringField, Required: true},
		{Name: "display_name", Kind: stringField, Optional: true},
		{Name: "target_kind", Kind: stringField, Required: true, Replace: true},
		{Name: "target", Kind: stringField, Required: true, Replace: true},
		{Name: "scale_mode", Kind: stringField, Required: true, Replace: true},
		{Name: "metric", Kind: stringField, Required: true},
		{Name: "target_bps", Kind: intField, Required: true},
		{Name: "min_capacity", Kind: intField, Optional: true},
		{Name: "max_capacity", Kind: intField, Optional: true},
		{Name: "min_profile_code", Kind: stringField, Optional: true},
		{Name: "max_profile_code", Kind: stringField, Optional: true},
		{Name: "max_monthly_amount_micros", Kind: intField, Required: true},
		{Name: "evaluation_window_seconds", Kind: intField, Required: true},
		{Name: "scale_out_cooldown_seconds", Kind: intField, Required: true},
		{Name: "scale_in_cooldown_seconds", Kind: intField, Required: true},
		{Name: "warmup_seconds", Kind: intField, Optional: true},
		{Name: "scale_in_stabilization_seconds", Kind: intField, Required: true},
		{Name: "enabled", Kind: boolField, Optional: true},
		{Name: "labels", Kind: stringMapField, Optional: true}},
)

func declarativeMutationBody(kind string, values map[string]any, deleting bool) (map[string]any, error) {
	spec, err := declarativeSpec(kind, values)
	if err != nil {
		return nil, err
	}
	document := map[string]any{
		"apiVersion": autoscalingAPIVersion,
		"kind":       kind,
		"metadata":   map[string]any{"name": values["name"], "labels": values["labels"]},
		"spec":       spec,
	}
	manifest, err := yaml.Marshal(document)
	if err != nil {
		return nil, fmt.Errorf("encode portable resource: %w", err)
	}
	return map[string]any{
		"manifests": string(manifest), "prune": false, "delete": deleting,
		"dry_run": false, "variables": map[string]string{}, "_project": values["project_id"],
	}, nil
}

func declarativeSpec(kind string, values map[string]any) (map[string]any, error) {
	fields := map[string][]string{
		"ComputeLaunchTemplate": {"display_name", "region", "zone", "machine_type", "image", "root_disk_mib", "ssh_key", "network", "subnet", "security_groups", "user_data", "public_endpoint", "deletion_protection"},
		"ComputeInstanceGroup":  {"display_name", "launch_template", "min_size", "max_size", "desired_size", "deletion_protection"},
		"AutoscalingPolicy":     {"display_name", "target_kind", "target", "scale_mode", "metric", "target_bps", "min_capacity", "max_capacity", "min_profile_code", "max_profile_code", "max_monthly_amount_micros", "evaluation_window_seconds", "scale_out_cooldown_seconds", "scale_in_cooldown_seconds", "warmup_seconds", "scale_in_stabilization_seconds", "enabled"},
	}
	names, ok := fields[kind]
	if !ok {
		return nil, fmt.Errorf("unsupported declarative resource kind %q", kind)
	}
	spec := map[string]any{}
	for _, name := range names {
		if value, exists := values[name]; exists && value != nil && fmt.Sprint(value) != "" {
			spec[portableYAMLField(name)] = value
		}
	}
	return spec, nil
}

func lowerCamel(value string) string {
	parts := strings.Split(value, "_")
	for i := 1; i < len(parts); i++ {
		parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
	}
	return strings.Join(parts, "")
}

func portableYAMLField(value string) string {
	switch value {
	case "root_disk_mib":
		return "rootDiskMiB"
	case "target_bps":
		return "targetBPS"
	default:
		return lowerCamel(value)
	}
}

func planDeclarativeMutation(ctx context.Context, api *configuredClient, body map[string]any) (map[string]any, error) {
	project := strings.TrimSpace(asString(body["_project"]))
	delete(body, "_project")
	if project == "" {
		return nil, errors.New("project_id is required")
	}
	preview := map[string]any{}
	request := make(map[string]any, len(body))
	for key, value := range body {
		request[key] = value
	}
	request["dry_run"] = true
	if err := api.Do(ctx, http.MethodPost, client.ProjectPath(project)+"/apply", request, "", &preview); err != nil {
		return nil, fmt.Errorf("preview declarative resource: %w", err)
	}
	receipt, ok := preview["receipt"]
	if !ok || receipt == nil {
		return nil, errors.New("DadiSpace preview returned no signed plan receipt")
	}
	body["plan_receipt"] = receipt
	return body, nil
}

func declarativeExportState(data map[string]any) map[string]any {
	manifest := strings.TrimSpace(asString(data["yaml"]))
	if manifest == "" {
		return data
	}
	var document struct {
		Metadata struct {
			Name   string            `yaml:"name"`
			Labels map[string]string `yaml:"labels"`
		} `yaml:"metadata"`
		Spec map[string]any `yaml:"spec"`
	}
	if yaml.Unmarshal([]byte(manifest), &document) != nil {
		return data
	}
	for key := range document.Metadata.Labels {
		if strings.HasPrefix(key, "dadispace.io/") {
			delete(document.Metadata.Labels, key)
		}
	}
	state := map[string]any{"name": document.Metadata.Name}
	if len(document.Metadata.Labels) > 0 {
		state["labels"] = document.Metadata.Labels
	}
	for key, value := range document.Spec {
		state[portableFieldName(key)] = value
	}
	return state
}

func portableFieldName(value string) string {
	runes := []rune(value)
	out := make([]rune, 0, len(runes)+4)
	for index, current := range runes {
		if index > 0 && unicode.IsUpper(current) {
			previous := runes[index-1]
			nextLower := index+1 < len(runes) && unicode.IsLower(runes[index+1])
			if unicode.IsLower(previous) || unicode.IsDigit(previous) || unicode.IsUpper(previous) && nextLower {
				out = append(out, '_')
			}
		}
		out = append(out, unicode.ToLower(current))
	}
	return strings.ReplaceAll(string(out), "_mi_b", "_mib")
}

func validateDeclarativeApplyResponse(data map[string]any) error {
	failures, _ := data["failures"].([]any)
	if len(failures) == 0 {
		return nil
	}
	return fmt.Errorf("declarative apply reported %d failed mutation(s)", len(failures))
}
