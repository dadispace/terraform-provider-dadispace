// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
)

func prepareComputeVolumes(ctx context.Context, api *configuredClient, body map[string]any) (map[string]any, error) {
	project := asString(body["_volume_project"])
	delete(body, "_volume_project")
	ids := asStrings(body["volume_ids"])
	if len(ids) == 0 {
		delete(body, "volume_ids")
		return body, nil
	}
	if len(ids) > 16 {
		return nil, fmt.Errorf("volume_ids accepts at most 16 distinct UUIDs")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		key := strings.ToLower(strings.TrimSpace(id))
		if key == "" || seen[key] {
			return nil, fmt.Errorf("volume_ids must contain distinct volume UUIDs")
		}
		seen[key] = true
	}
	var catalog struct {
		Capabilities struct {
			InitialVolumes bool `json:"initial_volumes"`
		} `json:"capabilities"`
	}
	if err := api.Do(ctx, http.MethodGet, client.ProjectPath(project)+"/compute/catalog?"+url.Values{"region": {asString(body["region"])}}.Encode(), nil, "", &catalog); err != nil {
		return nil, err
	}
	if !catalog.Capabilities.InitialVolumes {
		return nil, fmt.Errorf("API/region does not support initial volume attachments")
	}
	return body, nil
}

func readComputeVolumes(ctx context.Context, api *configuredClient, project, id string, data map[string]any) error {
	var volumes []struct {
		UID         string `json:"uid"`
		Independent *bool  `json:"independent_network_volume"`
		ReadOnly    bool   `json:"read_only"`
		Status      string `json:"attachment_status"`
	}
	if err := api.Do(ctx, http.MethodGet, client.ProjectPath(project)+"/compute/instances/"+client.Escape(id)+"/volumes", nil, "", &volumes); err != nil {
		return err
	}
	ids := []string{}
	for _, volume := range volumes {
		if volume.Independent == nil {
			return fmt.Errorf("API cannot classify existing volume attachments; upgrade it before refreshing volume_ids")
		}
		if *volume.Independent && !volume.ReadOnly && (volume.Status == "pending" || volume.Status == "attached" || volume.Status == "failed") {
			ids = append(ids, volume.UID)
		}
	}
	sort.Strings(ids)
	data["volume_ids"] = ids
	return nil
}
