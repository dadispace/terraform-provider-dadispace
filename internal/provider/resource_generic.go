// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
	frameworktimeouts "github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const privateResourceScopeKey = "resource_instance_scope_v1"

type resourceDescriptor struct {
	TypeName           string
	Description        string
	Fields             []field
	ProjectScoped      bool
	OrganizationScoped bool
	CreatePath         func(project string, values map[string]any) string
	ReadPath           func(project, id string) string
	ListPath           func(project string) string
	UpdatePath         func(project, id string, values map[string]any) string
	DeletePath         func(project, id string) string
	CreateMethod       string
	UpdateMethod       string
	IDFields           []string
	CanonicalID        func(string, map[string]any) (string, error)
	ValidateID         func(string) error
	Async              bool
	DeleteAsync        bool
	ValidateConfig     func(map[string]any) error
	CreateBody         func(map[string]any) (map[string]any, error)
	PrepareCreate      func(context.Context, *configuredClient, map[string]any) (map[string]any, error)
	ValidateResponse   func(map[string]any) error
	PrepareUpdate      func(context.Context, *configuredClient, string, string, map[string]any) (map[string]any, error)
	ResponseTransform  func(map[string]any) map[string]any
	PostCreate         func(context.Context, *configuredClient, string, string, map[string]any, string) (client.Operation, error)
	AdditionalCreate   func(context.Context, *configuredClient, string, string, map[string]any, string) error
	UpdateBody         func(map[string]any) (map[string]any, error)
	PostUpdate         func(context.Context, *configuredClient, string, string, map[string]any, string) (client.Operation, error)
	AdditionalUpdate   func(context.Context, *configuredClient, string, string, map[string]any, string) error
	ReadTransform      func(map[string]any) map[string]any
	ReadAugment        func(context.Context, *configuredClient, string, string, map[string]any) error
	LookupReadAugment  func(context.Context, *configuredClient, string, string, map[string]any) error
	DeleteHook         func(context.Context, *configuredClient, string, string) error
	DeleteStateHook    func(context.Context, *configuredClient, string, string, map[string]any, string) error
}

type managedResource struct {
	descriptor resourceDescriptor
	client     *configuredClient
}

var _ resource.ResourceWithUpgradeState = &managedResource{}

func newManagedResource(descriptor resourceDescriptor) func() resource.Resource {
	return func() resource.Resource { return &managedResource{descriptor: descriptor} }
}

func (r *managedResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.descriptor.TypeName
}
func (r *managedResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schemaFor(ctx, r.descriptor.Description, r.descriptor.Fields)
}
func (r *managedResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req.ProviderData, &resp.Diagnostics)
}
func (r *managedResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.descriptor.ProjectScoped && !r.descriptor.OrganizationScoped {
		importID(ctx, req, resp)
		return
	}
	project, id, ok := strings.Cut(req.ID, "/")
	if !ok || strings.TrimSpace(project) == "" || strings.TrimSpace(id) == "" {
		resp.Diagnostics.AddError("Invalid import identifier", "Use PROJECT_ID/RESOURCE_ID.")
		return
	}
	if r.descriptor.ValidateID != nil {
		if err := r.descriptor.ValidateID(id); err != nil {
			resp.Diagnostics.AddError("Invalid import identifier", err.Error())
			return
		}
	}
	scopeField := "project_id"
	if r.descriptor.OrganizationScoped {
		scopeField = "organization_id"
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(scopeField), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

func organizationFromValues(api *configuredClient, values map[string]any, diagnostics interface{ AddError(string, string) }) (string, bool) {
	configured := strings.TrimSpace(asString(values["organization_id"]))
	if configured == "" {
		configured = strings.TrimSpace(api.DefaultOrganization)
	}
	if configured == "" {
		diagnostics.AddError("Missing Organization", "organization_id is required when the provider has no default_organization")
		return "", false
	}
	return configured, true
}

func resourceProject(ctx context.Context, state tfsdk.State, api *configuredClient, diagnostics interface {
	AddError(string, string)
}) (string, bool) {
	var configured types.String
	diags := state.GetAttribute(ctx, path.Root("project_id"), &configured)
	if diags.HasError() {
		diagnostics.AddError("Unable to read Project", diags.Errors()[0].Detail())
		return "", false
	}
	value := ""
	if !configured.IsNull() && !configured.IsUnknown() {
		value = configured.ValueString()
	}
	project, err := api.Project(value)
	if err != nil {
		diagnostics.AddError("Missing Project", err.Error())
		return "", false
	}
	return project, true
}

func idFrom(data map[string]any, candidates []string) string {
	for _, candidate := range candidates {
		if raw, ok := data[candidate]; ok && raw != nil {
			if value := strings.TrimSpace(client.StringID(raw)); value != "" {
				return value
			}
		}
	}
	for _, candidate := range []string{"uid", "id", "resource_id"} {
		if raw, ok := data[candidate]; ok && raw != nil {
			if value := strings.TrimSpace(client.StringID(raw)); value != "" {
				return value
			}
		}
	}
	return ""
}

func (r *managedResource) configuredOperationContext(
	ctx context.Context,
	value frameworktimeouts.Value,
	operation string,
	diagnostics *diag.Diagnostics,
) (context.Context, context.CancelFunc) {
	fallback := 30 * time.Minute
	if r.client != nil && r.client.OperationTimeout > 0 {
		fallback = r.client.OperationTimeout
	}
	var (
		duration time.Duration
		diags    diag.Diagnostics
	)
	switch operation {
	case "create":
		duration, diags = value.Create(ctx, fallback)
	case "read":
		duration, diags = value.Read(ctx, fallback)
	case "update":
		duration, diags = value.Update(ctx, fallback)
	case "delete":
		duration, diags = value.Delete(ctx, fallback)
	default:
		duration = fallback
	}
	diagnostics.Append(diags...)
	if diagnostics.HasError() {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, duration)
}

func (r *managedResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var configuredTimeouts frameworktimeouts.Value
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("timeouts"), &configuredTimeouts)...)
	operationCtx, operationCancel := r.configuredOperationContext(ctx, configuredTimeouts, "create", &resp.Diagnostics)
	defer operationCancel()
	if resp.Diagnostics.HasError() {
		return
	}
	ctx = operationCtx
	values := readPlan(ctx, req.Plan, r.descriptor.Fields, &resp.Diagnostics)
	readWriteOnlyConfig(ctx, req.Config, r.descriptor.Fields, values, &resp.Diagnostics)
	defer redactDatabaseConsentDiagnostics(r.descriptor, values, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	project := ""
	if r.descriptor.ProjectScoped {
		var ok bool
		project, ok = projectFromValues(r.client, values, &resp.Diagnostics)
		if !ok {
			return
		}
		values["project_id"] = project
	} else if r.descriptor.OrganizationScoped {
		var ok bool
		project, ok = organizationFromValues(r.client, values, &resp.Diagnostics)
		if !ok {
			return
		}
		values["organization_id"] = project
	}
	if r.descriptor.ValidateConfig != nil {
		if err := r.descriptor.ValidateConfig(values); err != nil {
			resp.Diagnostics.AddError("Invalid resource configuration", err.Error())
			return
		}
	}
	body := values
	var err error
	if r.descriptor.CreateBody != nil {
		body, err = r.descriptor.CreateBody(values)
		if err != nil {
			resp.Diagnostics.AddError("Invalid resource configuration", err.Error())
			return
		}
	}
	if r.descriptor.PrepareCreate != nil {
		body, err = r.descriptor.PrepareCreate(ctx, r.client, body)
		if err != nil {
			resp.Diagnostics.AddError("Unable to prepare resource request", err.Error())
			return
		}
	}
	method := r.descriptor.CreateMethod
	if method == "" {
		method = http.MethodPost
	}
	key := idempotencyKey(r.descriptor.TypeName+"-create", project, "", values)
	var data map[string]any
	if err := r.client.Do(ctx, method, r.descriptor.CreatePath(project, values), body, key, &data); err != nil {
		resp.Diagnostics.AddError("Unable to create "+r.descriptor.TypeName, err.Error())
		return
	}
	if r.descriptor.ValidateResponse != nil {
		if err := r.descriptor.ValidateResponse(data); err != nil {
			resp.Diagnostics.AddError("DadiSpace rejected "+r.descriptor.TypeName+" creation", err.Error())
			return
		}
	}
	if r.descriptor.ResponseTransform != nil {
		data = r.descriptor.ResponseTransform(data)
	}
	id := idFrom(data, r.descriptor.IDFields)
	if r.descriptor.Async {
		raw, _ := json.Marshal(data)
		var operation client.Operation
		_ = json.Unmarshal(raw, &operation)
		resolved, waitErr := r.client.WaitOperation(ctx, project, operation)
		if waitErr != nil {
			resp.Diagnostics.AddError("DadiSpace operation failed", waitErr.Error())
			return
		}
		if resolved != "" {
			id = resolved
		}
	}
	if id != "" && r.descriptor.CanonicalID != nil {
		id, err = r.descriptor.CanonicalID(id, values)
		if err != nil {
			resp.Diagnostics.AddError("DadiSpace returned an invalid resource identity", err.Error())
			return
		}
	}
	if id == "" {
		resp.Diagnostics.AddError("DadiSpace returned no resource identifier", "Creation succeeded but the response contained neither id, uid, nor resource_id.")
		return
	}
	setPlannedState(ctx, req.Plan, &resp.State, r.descriptor.Fields, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	setAPIState(ctx, &resp.State, r.descriptor.Fields, data, true, &resp.Diagnostics)
	scope := newPrivateResourceScope()
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, privateResourceScopeKey, []byte(strconv.Quote(scope)))...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.descriptor.PostCreate != nil {
		hookKey := idempotencyKey(r.descriptor.TypeName+"-post-create", project, id, values)
		operation, hookErr := r.descriptor.PostCreate(ctx, r.client, project, id, values, hookKey)
		if hookErr != nil {
			resp.Diagnostics.AddError("Unable to complete "+r.descriptor.TypeName+" creation", hookErr.Error())
			return
		}
		if _, waitErr := r.client.WaitOperation(ctx, project, operation); waitErr != nil {
			resp.Diagnostics.AddError("DadiSpace post-create operation failed", waitErr.Error())
			return
		}
	}
	if r.descriptor.AdditionalCreate != nil {
		hookKey := idempotencyKey(r.descriptor.TypeName+"-additional-create", project, id, values)
		if err := r.descriptor.AdditionalCreate(ctx, r.client, project, id, values, hookKey); err != nil {
			resp.Diagnostics.AddError("Unable to complete "+r.descriptor.TypeName+" governance", err.Error())
			return
		}
	}
	r.readAfterMutation(ctx, project, id, &resp.State, &resp.Diagnostics)
}

func projectFromValues(api *configuredClient, values map[string]any, diagnostics interface {
	AddError(string, string)
}) (string, bool) {
	configured, _ := values["project_id"].(string)
	project, err := api.Project(configured)
	if err != nil {
		diagnostics.AddError("Missing Project", err.Error())
		return "", false
	}
	return project, true
}

func (r *managedResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var configuredTimeouts frameworktimeouts.Value
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("timeouts"), &configuredTimeouts)...)
	operationCtx, operationCancel := r.configuredOperationContext(ctx, configuredTimeouts, "read", &resp.Diagnostics)
	defer operationCancel()
	if resp.Diagnostics.HasError() {
		return
	}
	ctx = operationCtx
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() || id.IsNull() {
		return
	}
	if r.descriptor.ValidateID != nil {
		if err := r.descriptor.ValidateID(id.ValueString()); err != nil {
			resp.Diagnostics.AddError("Invalid resource identifier", err.Error())
			return
		}
	}
	project := ""
	if r.descriptor.ProjectScoped {
		var ok bool
		project, ok = resourceProject(ctx, req.State, r.client, &resp.Diagnostics)
		if !ok {
			return
		}
	} else if r.descriptor.OrganizationScoped {
		values := readState(ctx, req.State, r.descriptor.Fields, &resp.Diagnostics)
		var ok bool
		project, ok = organizationFromValues(r.client, values, &resp.Diagnostics)
		if !ok {
			return
		}
	}
	r.readAfterMutation(ctx, project, id.ValueString(), &resp.State, &resp.Diagnostics)
}

func (r *managedResource) refreshState(ctx context.Context, project, id string) (map[string]any, error) {
	if r.descriptor.ReadPath != nil {
		var data map[string]any
		err := r.client.Do(ctx, http.MethodGet, r.descriptor.ReadPath(project, id), nil, "", &data)
		if err == nil && r.descriptor.ReadTransform != nil {
			data = r.descriptor.ReadTransform(data)
		}
		if err == nil && r.descriptor.ReadAugment != nil {
			err = r.descriptor.ReadAugment(ctx, r.client, project, id, data)
		}
		return data, err
	}
	if r.descriptor.ListPath == nil {
		return nil, errorsNew("resource has no read endpoint")
	}
	var rows []map[string]any
	if err := r.client.Do(ctx, http.MethodGet, r.descriptor.ListPath(project), nil, "", &rows); err != nil {
		return nil, err
	}
	for _, row := range rows {
		if idFrom(row, r.descriptor.IDFields) == id {
			if r.descriptor.ReadTransform != nil {
				row = r.descriptor.ReadTransform(row)
			}
			if r.descriptor.ReadAugment != nil {
				if err := r.descriptor.ReadAugment(ctx, r.client, project, id, row); err != nil {
					return nil, err
				}
			}
			return row, nil
		}
	}
	return nil, &client.APIError{StatusCode: http.StatusNotFound, Message: "resource not found"}
}

func (r *managedResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var configuredTimeouts frameworktimeouts.Value
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("timeouts"), &configuredTimeouts)...)
	operationCtx, operationCancel := r.configuredOperationContext(ctx, configuredTimeouts, "update", &resp.Diagnostics)
	defer operationCancel()
	if resp.Diagnostics.HasError() {
		return
	}
	ctx = operationCtx
	values := readPlan(ctx, req.Plan, r.descriptor.Fields, &resp.Diagnostics)
	readWriteOnlyConfig(ctx, req.Config, r.descriptor.Fields, values, &resp.Diagnostics)
	// Computed values are deliberately unknown in an update plan. Merge their
	// last observed state before constructing concurrency-aware API requests
	// (for example LoadBalancerSpace expected_generation), while allowing every
	// configured plan value to remain authoritative.
	for key, value := range readState(ctx, req.State, r.descriptor.Fields, &resp.Diagnostics) {
		if _, planned := values[key]; !planned {
			values[key] = value
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if r.descriptor.ValidateID != nil {
		if err := r.descriptor.ValidateID(id.ValueString()); err != nil {
			resp.Diagnostics.AddError("Invalid resource identifier", err.Error())
			return
		}
	}
	project := ""
	if r.descriptor.ProjectScoped {
		var ok bool
		project, ok = projectFromValues(r.client, values, &resp.Diagnostics)
		if !ok {
			return
		}
	} else if r.descriptor.OrganizationScoped {
		var ok bool
		project, ok = organizationFromValues(r.client, values, &resp.Diagnostics)
		if !ok {
			return
		}
	}
	if r.descriptor.ValidateConfig != nil {
		if err := r.descriptor.ValidateConfig(values); err != nil {
			resp.Diagnostics.AddError("Invalid resource update", err.Error())
			return
		}
	}
	scope := privateResourceScope(ctx, req.Private, id.ValueString(), &resp.Diagnostics)
	key := idempotencyKey(r.descriptor.TypeName+"-update", project, scope, values)
	var data map[string]any
	if r.descriptor.UpdatePath != nil {
		body := values
		var err error
		if r.descriptor.UpdateBody != nil {
			body, err = r.descriptor.UpdateBody(values)
			if err != nil {
				resp.Diagnostics.AddError("Invalid resource update", err.Error())
				return
			}
		}
		if r.descriptor.PrepareUpdate != nil {
			body, err = r.descriptor.PrepareUpdate(ctx, r.client, project, id.ValueString(), body)
			if err != nil {
				resp.Diagnostics.AddError("Unable to prepare resource update", err.Error())
				return
			}
		}
		method := r.descriptor.UpdateMethod
		if method == "" {
			method = http.MethodPatch
		}
		if err := r.client.Do(ctx, method, r.descriptor.UpdatePath(project, id.ValueString(), values), body, key, &data); err != nil {
			resp.Diagnostics.AddError("Unable to update "+r.descriptor.TypeName, err.Error())
			return
		}
		if r.descriptor.ValidateResponse != nil {
			if err := r.descriptor.ValidateResponse(data); err != nil {
				resp.Diagnostics.AddError("DadiSpace rejected "+r.descriptor.TypeName+" update", err.Error())
				return
			}
		}
		if r.descriptor.ResponseTransform != nil {
			data = r.descriptor.ResponseTransform(data)
		}
		if r.descriptor.Async {
			raw, _ := json.Marshal(data)
			var operation client.Operation
			_ = json.Unmarshal(raw, &operation)
			if _, err := r.client.WaitOperation(ctx, project, operation); err != nil {
				resp.Diagnostics.AddError("DadiSpace update operation failed", err.Error())
				return
			}
		}
	}
	if r.descriptor.AdditionalUpdate != nil {
		if err := r.descriptor.AdditionalUpdate(ctx, r.client, project, id.ValueString(), values, key); err != nil {
			resp.Diagnostics.AddError("Unable to reconcile "+r.descriptor.TypeName, err.Error())
			return
		}
	}
	setPlannedState(ctx, req.Plan, &resp.State, r.descriptor.Fields, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	setAPIState(ctx, &resp.State, r.descriptor.Fields, data, true, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.descriptor.PostUpdate != nil {
		hookKey := idempotencyKey(r.descriptor.TypeName+"-post-update", project, scope, values)
		operation, hookErr := r.descriptor.PostUpdate(ctx, r.client, project, id.ValueString(), values, hookKey)
		if hookErr != nil {
			resp.Diagnostics.AddError("Unable to complete "+r.descriptor.TypeName+" update", hookErr.Error())
			return
		}
		if _, waitErr := r.client.WaitOperation(ctx, project, operation); waitErr != nil {
			resp.Diagnostics.AddError("DadiSpace post-update operation failed", waitErr.Error())
			return
		}
	}
	r.readAfterMutation(ctx, project, id.ValueString(), &resp.State, &resp.Diagnostics)
}

func (r *managedResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var configuredTimeouts frameworktimeouts.Value
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("timeouts"), &configuredTimeouts)...)
	operationCtx, operationCancel := r.configuredOperationContext(ctx, configuredTimeouts, "delete", &resp.Diagnostics)
	defer operationCancel()
	if resp.Diagnostics.HasError() {
		return
	}
	ctx = operationCtx
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.descriptor.ValidateID != nil {
		if err := r.descriptor.ValidateID(id.ValueString()); err != nil {
			resp.Diagnostics.AddError("Invalid resource identifier", err.Error())
			return
		}
	}
	project := ""
	if r.descriptor.ProjectScoped {
		var ok bool
		project, ok = resourceProject(ctx, req.State, r.client, &resp.Diagnostics)
		if !ok {
			return
		}
	} else if r.descriptor.OrganizationScoped {
		values := readState(ctx, req.State, r.descriptor.Fields, &resp.Diagnostics)
		var ok bool
		project, ok = organizationFromValues(r.client, values, &resp.Diagnostics)
		if !ok {
			return
		}
	}
	values := readState(ctx, req.State, r.descriptor.Fields, &resp.Diagnostics)
	if r.descriptor.DeleteStateHook != nil {
		scope := privateResourceScope(ctx, req.Private, id.ValueString(), &resp.Diagnostics)
		if err := r.descriptor.DeleteStateHook(ctx, r.client, project, id.ValueString(), values, idempotencyKey(r.descriptor.TypeName+"-delete", project, scope, values)); err != nil && !client.IsNotFound(err) {
			resp.Diagnostics.AddError("Unable to delete "+r.descriptor.TypeName, err.Error())
		}
		return
	}
	if r.descriptor.DeleteHook != nil {
		if err := r.descriptor.DeleteHook(ctx, r.client, project, id.ValueString()); err != nil && !client.IsNotFound(err) {
			resp.Diagnostics.AddError("Unable to delete "+r.descriptor.TypeName, err.Error())
		}
		return
	}
	if r.descriptor.DeletePath == nil {
		return
	}
	var operation client.Operation
	scope := privateResourceScope(ctx, req.Private, id.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Do(ctx, http.MethodDelete, r.descriptor.DeletePath(project, id.ValueString()), nil, idempotencyKey(r.descriptor.TypeName+"-delete", project, scope, map[string]any{"id": id.ValueString()}), &operation)
	if client.IsNotFound(err) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to delete "+r.descriptor.TypeName, err.Error())
		return
	}
	if r.descriptor.DeleteAsync && operation.ID != "" {
		if _, err := r.client.WaitOperation(ctx, project, operation); err != nil {
			resp.Diagnostics.AddError("DadiSpace delete operation failed", err.Error())
			return
		}
	}
	if r.descriptor.DeleteAsync && r.descriptor.ReadPath != nil {
		if err := r.client.WaitDeleted(ctx, r.descriptor.ReadPath(project, id.ValueString())); err != nil {
			resp.Diagnostics.AddError("Timed out waiting for deletion", err.Error())
		}
	}
}

func (r *managedResource) readAfterMutation(ctx context.Context, project, id string, state *tfsdk.State, diagnostics *diag.Diagnostics) {
	data, err := r.refreshState(ctx, project, id)
	if client.IsNotFound(err) {
		state.RemoveResource(ctx)
		return
	}
	if err != nil {
		diagnostics.AddError("Unable to read "+r.descriptor.TypeName, err.Error())
		return
	}
	setAPIState(ctx, state, r.descriptor.Fields, data, false, diagnostics)
	diagnostics.Append(state.SetAttribute(ctx, path.Root("id"), id)...)
}

func idempotencyKey(kind, project, resourceScope string, values map[string]any) string {
	canonical, err := json.Marshal(struct {
		Kind          string         `json:"kind"`
		Project       string         `json:"project,omitempty"`
		ResourceScope string         `json:"resource_scope,omitempty"`
		Values        map[string]any `json:"values,omitempty"`
	}{
		Kind:          kind,
		Project:       project,
		ResourceScope: resourceScope,
		Values:        values,
	})
	if err != nil {
		canonical = []byte(fmt.Sprintf("%s\x00%s\x00%s\x00%v", kind, project, resourceScope, values))
	}
	digest := sha256.Sum256(canonical)
	return "tf-" + hex.EncodeToString(digest[:])
}

func newPrivateResourceScope() string {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		fallback := sha256.Sum256([]byte(fmt.Sprintf("%d", time.Now().UnixNano())))
		return hex.EncodeToString(fallback[:16])
	}
	return hex.EncodeToString(random)
}

type privateStateReader interface {
	GetKey(context.Context, string) ([]byte, diag.Diagnostics)
}

func privateResourceScope(ctx context.Context, private privateStateReader, fallback string, diagnostics *diag.Diagnostics) string {
	if private == nil {
		return fallback
	}
	raw, diags := private.GetKey(ctx, privateResourceScopeKey)
	diagnostics.Append(diags...)
	if diagnostics.HasError() || len(raw) == 0 {
		return fallback
	}
	var scope string
	if err := json.Unmarshal(raw, &scope); err != nil || strings.TrimSpace(scope) == "" {
		diagnostics.AddWarning(
			"Invalid private resource identity",
			"The provider could not decode its private resource identity and will safely derive this operation's idempotency key from the public resource ID.",
		)
		return fallback
	}
	return scope
}

func errorsNew(message string) error { return fmt.Errorf("%s", message) }
