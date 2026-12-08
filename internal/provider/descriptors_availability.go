// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
)

// Project-wide NetworkSpace resources (virtual networks, security groups)
// never belong to an Environment; the API rejects environment_id and instead
// lists which Environments may use them. environment_id stays in the schema
// only for state compatibility and must be empty.
func withProjectWideAvailability(descriptor resourceDescriptor, collection string) resourceDescriptor {
	kind := strings.ReplaceAll(descriptor.TypeName, "_", " ")
	fields := append([]field(nil), descriptor.Fields...)
	fields = append(fields,
		field{Name: "available_to", Kind: stringField, Optional: true, Computed: true,
			Description: "Which Project Environments may use this " + kind + ": `all` (default) or `selected`."},
		field{Name: "available_environment_ids", Kind: stringSetField, Optional: true, Computed: true,
			Description: "Environment UIDs allowed when `available_to` is `selected`. Changed in place."},
		field{Name: "environment_id", Kind: stringField, Optional: true,
			Description: "Not supported: " + kind + "s are Project-wide. Use `available_to` and `available_environment_ids`. Kept for state compatibility; must be empty."},
	)
	descriptor.Fields = fields

	validate := descriptor.ValidateConfig
	descriptor.ValidateConfig = func(values map[string]any) error {
		if strings.TrimSpace(asString(values["environment_id"])) != "" {
			return fmt.Errorf("%ss are Project-wide and cannot belong to an Environment; use available_to = \"selected\" and available_environment_ids", kind)
		}
		if err := validateAvailability(values); err != nil {
			return err
		}
		if validate != nil {
			return validate(values)
		}
		return nil
	}

	createBody := descriptor.CreateBody
	descriptor.CreateBody = func(values map[string]any) (map[string]any, error) {
		body, err := createBody(values)
		if err != nil {
			return nil, err
		}
		for _, key := range []string{"available_to", "available_environment_ids"} {
			if value, ok := values[key]; ok {
				body[key] = value
			}
		}
		return body, nil
	}

	additional := descriptor.AdditionalUpdate
	descriptor.AdditionalUpdate = func(ctx context.Context, api *configuredClient, project, id string, values map[string]any, key string) error {
		if mode := asString(values["available_to"]); mode != "" {
			body := map[string]any{"available_to": mode, "expected_generation": values["desired_generation"]}
			if mode == "selected" {
				body["available_environment_ids"] = asStrings(values["available_environment_ids"])
			}
			path := client.ProjectPath(project) + collection + "/" + client.Escape(id) + "/availability"
			if err := api.Do(ctx, http.MethodPut, path, body, key+"-availability", nil); err != nil {
				return fmt.Errorf("update %s availability: %w", kind, err)
			}
		}
		if additional != nil {
			return additional(ctx, api, project, id, values, key)
		}
		return nil
	}
	return descriptor
}

func validateAvailability(values map[string]any) error {
	mode := asString(values["available_to"])
	ids := asStrings(values["available_environment_ids"])
	switch {
	case mode != "" && mode != "all" && mode != "selected":
		return errors.New("available_to must be all or selected")
	case mode == "selected" && len(ids) == 0:
		return errors.New("available_to = \"selected\" requires available_environment_ids")
	case mode != "selected" && len(ids) > 0:
		return errors.New("available_environment_ids requires available_to = \"selected\"")
	}
	return nil
}
