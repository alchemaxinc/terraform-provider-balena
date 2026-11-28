package provider

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// UpgradeState returns an upgrader for each schema version before the current one. Each upgrader keeps the stored
// attributes whose values still convert to the current types, and sets the others to null. Read fills them in on the
// next refresh.
func (r *entityResource) UpgradeState(context.Context) map[int64]resource.StateUpgrader {
	current := r.model.SchemaVersion(r.entity.TerraformName)
	upgraders := make(map[int64]resource.StateUpgrader, current)
	for version := int64(0); version < current; version++ {
		upgraders[version] = resource.StateUpgrader{StateUpgrader: r.upgradeState}
	}
	return upgraders
}

// upgradeState reads the raw JSON of the stored state, because no prior schema is kept: an older model can have
// any type for a field.
func (r *entityResource) upgradeState(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
	if req.RawState == nil || req.RawState.JSON == nil {
		resp.Diagnostics.AddError("Unable to upgrade the state of "+r.typeName(),
			"The stored state is not JSON. Remove the resource from the state, and import it again.")
		return
	}
	var stored map[string]json.RawMessage
	if err := json.Unmarshal(req.RawState.JSON, &stored); err != nil {
		resp.Diagnostics.AddError("Unable to upgrade the state of "+r.typeName(),
			"The stored state is not a JSON object: "+err.Error())
		return
	}

	values := make(map[string]attr.Value, len(r.schema.Attributes))
	var dropped []string
	for name, a := range r.schema.Attributes {
		raw, ok := stored[name]
		if !ok {
			continue
		}
		v, err := storedValue(ctx, a.GetType(), raw)
		if err != nil {
			dropped = append(dropped, name)
			continue
		}
		values[name] = v
	}
	raw, err := r.stateValue(ctx, values)
	if err != nil {
		resp.Diagnostics.AddError("Unable to upgrade the state of "+r.typeName(), err.Error())
		return
	}
	slices.Sort(dropped)
	tflog.Debug(ctx, "upgraded state", map[string]any{"entity": r.entity.TerraformName, "dropped": dropped})
	resp.State.Raw = raw
}

func storedValue(ctx context.Context, t attr.Type, raw json.RawMessage) (attr.Value, error) {
	tv, err := tfprotov6.RawState{JSON: raw}.UnmarshalWithOpts(t.TerraformType(ctx), tfprotov6.UnmarshalOpts{
		ValueFromJSONOpts: tftypes.ValueFromJSONOpts{IgnoreUndefinedAttributes: true},
	})
	if err != nil {
		return nil, err
	}
	return t.ValueFromTerraform(ctx, tv)
}
