package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// ModifyPlan refuses to create an entity of the overlay's import_only list, and plans each null_fields entry as
// null. When the plan changes the row, it also marks as unknown each computed attribute that the configuration does
// not set, except id. A PATCH can change these attributes, for example update_timestamp. The framework marks them
// only for a change that exists before the plan modifiers run, and a null_fields entry can add a change here.
func (r *entityResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	if req.State.Raw.IsNull() && r.model.Overlay.IsImportOnly(r.entity.TerraformName) {
		resp.Diagnostics.AddError(
			r.typeName()+" can only be imported",
			"Terraform cannot create a "+r.typeName()+", because this entity can only be imported.\n\n"+
				importAdvice(r.typeName()),
		)
		return
	}
	config, diags := r.values(ctx, req.Config.Raw)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	nulls := r.nullFieldNames(config[ATTR_NULL_FIELDS])

	if !req.State.Raw.IsNull() {
		state, diags := r.values(ctx, req.State.Raw)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		if r.planChanges(ctx, config, state, nulls) {
			resp.Diagnostics.Append(r.markUnknown(ctx, &resp.Plan, config, nulls)...)
		}
	}
	for name := range nulls {
		t := r.schema.Attributes[name].GetType().TerraformType(ctx)
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(name), tftypes.NewValue(t, nil))...)
	}
}

// planChanges reports whether the plan changes the row: a known configured value differs from the state, or a
// null_fields entry names a field that is not null.
func (r *entityResource) planChanges(ctx context.Context, config, state map[string]attr.Value, nulls map[string]bool) bool {
	for _, f := range r.entity.Fields {
		v := config[f.TerraformName]
		if !r.configurable(f) || v.IsNull() || v.IsUnknown() {
			continue
		}
		if !sameValue(ctx, v, state[f.TerraformName]) {
			return true
		}
	}
	for name := range nulls {
		if !state[name].IsNull() {
			return true
		}
	}
	return false
}

func (r *entityResource) markUnknown(ctx context.Context, plan *tfsdk.Plan, config map[string]attr.Value, nulls map[string]bool) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, f := range r.entity.Fields {
		name := f.TerraformName
		a := r.schema.Attributes[name]
		if name == ATTR_ID || nulls[name] || !a.IsComputed() || !config[name].IsNull() {
			continue
		}
		unknown := tftypes.NewValue(a.GetType().TerraformType(ctx), tftypes.UnknownValue)
		diags.Append(plan.SetAttribute(ctx, path.Root(name), unknown)...)
	}
	return diags
}

// ValidateConfig checks each known null_fields entry. It must name a writable and nullable field that the
// configuration does not also set. An unknown entry passes, because its name is not known yet.
func (r *entityResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	config, diags := r.values(ctx, req.Config.Raw)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	set, ok := config[ATTR_NULL_FIELDS].(basetypes.SetValue)
	if !ok || set.IsNull() || set.IsUnknown() {
		return
	}
	for _, elem := range set.Elements() {
		s, ok := elem.(basetypes.StringValue)
		if !ok || s.IsNull() || s.IsUnknown() {
			continue
		}
		if summary, detail := r.nullFieldProblem(s.ValueString(), config); summary != "" {
			resp.Diagnostics.AddAttributeError(path.Root(ATTR_NULL_FIELDS), summary, detail)
		}
	}
}

func (r *entityResource) nullFieldProblem(name string, config map[string]attr.Value) (string, string) {
	f, ok := r.entity.FieldByTerraformName(name)
	switch {
	case !ok:
		return "null_fields names an unknown field", fmt.Sprintf("%s has no field %q.", r.typeName(), name)
	case !r.writable(f):
		return "null_fields names a read-only field",
			fmt.Sprintf("The field %q of %s is read-only, so Terraform cannot set it to null.", name, r.typeName())
	case !f.Nullable:
		return "null_fields names a field that cannot be null",
			fmt.Sprintf("The API does not accept null for the field %q of %s.", name, r.typeName())
	case !config[name].IsNull():
		return "null_fields names a configured field",
			fmt.Sprintf("The configuration sets the field %q, and null_fields also names it. Remove one of the two.", name)
	}
	return "", ""
}
