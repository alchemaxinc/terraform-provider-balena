package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
	"github.com/alchemaxinc/terraform-provider-balena/internal/pine"
)

const (
	// ATTR_ID is the attribute that holds the numeric id of a row.
	ATTR_ID = "id"
	// TYPE_NAME_PREFIX starts the Terraform type name of each entity.
	TYPE_NAME_PREFIX = "balena_"
)

var (
	_ resource.ResourceWithConfigure      = (*entityResource)(nil)
	_ resource.ResourceWithImportState    = (*entityResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*entityResource)(nil)
	_ resource.ResourceWithValidateConfig = (*entityResource)(nil)
	_ resource.ResourceWithUpgradeState   = (*entityResource)(nil)
)

// entityResource manages the rows of one entity of the model through Pine.
type entityResource struct {
	entity   model.Entity
	model    *model.Model
	schema   rschema.Schema
	rejected *rejectedFields
	client   *pine.Client
}

// fieldValue is the value that the configuration asks for one field.
type fieldValue struct {
	field model.Field
	value attr.Value
}

func newEntityResource(e model.Entity, m *model.Model, rejected *rejectedFields) func() resource.Resource {
	s := resourceSchema(e, m)
	return func() resource.Resource {
		return &entityResource{entity: e, model: m, schema: s, rejected: rejected}
	}
}

// Metadata gives the resource the type name of its entity.
func (r *entityResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = r.typeName()
}

// Schema returns the schema that the model gives for the entity.
func (r *entityResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema
}

// Configure takes the Pine client of the provider. The provider data is nil when Terraform validates the
// configuration before it configures the provider.
func (r *entityResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*pine.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data",
			fmt.Sprintf("The provider gave %T to %s, not a *pine.Client. Report this problem to the provider developers.",
				req.ProviderData, r.typeName()),
		)
		return
	}
	r.client = c
}

// Create posts the configured fields. It writes the state as soon as the API returns the id. Then a failure in a
// later step leaves a tainted row in the state, not a row that Terraform does not know. If an API hook changed a
// configured value, Create patches it one time. Then it always reads the row, because the POST response is the
// default view, which does not have all the fields.
func (r *entityResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !r.hasClient(&resp.Diagnostics) {
		return
	}
	plan, diags := r.values(ctx, req.Plan.Raw)
	resp.Diagnostics.Append(diags...)
	config, diags := r.values(ctx, req.Config.Raw)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	wanted := r.desired(config, plan)
	body, err := requestBody(wanted)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create "+r.typeName(), err.Error())
		return
	}

	tflog.Debug(ctx, "creating row", map[string]any{"entity": r.entity.TerraformName, "fields": fieldNames(wanted)})
	created, err := r.client.Create(ctx, r.entity.TerraformName, body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create "+r.typeName(), r.createErrorDetail(err))
		return
	}
	id, err := r.createdID(created)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create "+r.typeName(), err.Error()+"\n\n"+importAdvice(r.typeName()))
		return
	}
	resp.Diagnostics.Append(r.setState(ctx, &resp.State, id, created, nil, plan[ATTR_NULL_FIELDS])...)

	if changed := r.mismatches(ctx, wanted, created); len(changed) > 0 {
		patch, err := requestBody(changed)
		if err == nil {
			tflog.Debug(ctx, "patching values that an API hook changed", map[string]any{
				"entity": r.entity.TerraformName, "id": id, "fields": fieldNames(changed),
			})
			err = r.client.Patch(ctx, r.entity.TerraformName, id, patch)
		}
		if err != nil {
			r.createFailed(&resp.Diagnostics, id, fmt.Sprintf(
				"an API hook changed %s, and the PATCH that sets the configured values failed: %s",
				strings.Join(fieldNames(changed), ", "), err))
			return
		}
	}

	row, rejected, err := r.readRow(ctx, id)
	r.warnRejected(&resp.Diagnostics, rejected)
	if err != nil {
		r.createFailed(&resp.Diagnostics, id, "the read of the row failed: "+err.Error())
		return
	}
	if differ := r.mismatches(ctx, wanted, row); len(differ) > 0 {
		resp.Diagnostics.Append(r.setState(ctx, &resp.State, id, row, nil, plan[ATTR_NULL_FIELDS])...)
		r.createFailed(&resp.Diagnostics, id, "the API did not keep the configured values of these fields: "+
			strings.Join(fieldNames(differ), ", "))
		return
	}
	resp.Diagnostics.Append(r.setState(ctx, &resp.State, id, row, wanted, plan[ATTR_NULL_FIELDS])...)
}

// Read reads all the fields of the row. It removes the resource from the state when the row does not exist.
func (r *entityResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !r.hasClient(&resp.Diagnostics) {
		return
	}
	state, diags := r.values(ctx, req.State.Raw)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, diags := r.stateID(state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	row, rejected, err := r.readRow(ctx, id)
	r.warnRejected(&resp.Diagnostics, rejected)
	if pine.IsNotFound(err) {
		tflog.Debug(ctx, "row not found, removing it from the state", map[string]any{"entity": r.entity.TerraformName, "id": id})
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+r.typeName(), err.Error())
		return
	}
	resp.Diagnostics.Append(r.setState(ctx, &resp.State, id, row, nil, state[ATTR_NULL_FIELDS])...)
}

// Update patches each configured field that differs from the state, and each null_fields entry. Then it reads the
// row, because a PATCH can change other fields.
func (r *entityResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !r.hasClient(&resp.Diagnostics) {
		return
	}
	plan, diags := r.values(ctx, req.Plan.Raw)
	resp.Diagnostics.Append(diags...)
	state, diags := r.values(ctx, req.State.Raw)
	resp.Diagnostics.Append(diags...)
	config, diags := r.values(ctx, req.Config.Raw)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, diags := r.stateID(state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	wanted := r.desired(config, plan)
	var changed []fieldValue
	for _, w := range wanted {
		if w.value.IsNull() || !sameValue(ctx, w.value, state[w.field.TerraformName]) {
			changed = append(changed, w)
		}
	}
	if len(changed) > 0 {
		body, err := requestBody(changed)
		if err == nil {
			tflog.Debug(ctx, "patching row", map[string]any{
				"entity": r.entity.TerraformName, "id": id, "fields": fieldNames(changed),
			})
			err = r.client.Patch(ctx, r.entity.TerraformName, id, body)
		}
		if err != nil {
			resp.Diagnostics.AddError("Unable to update "+r.typeName(), err.Error())
			return
		}
	}

	row, rejected, err := r.readRow(ctx, id)
	r.warnRejected(&resp.Diagnostics, rejected)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+r.typeName()+" after the update", err.Error())
		return
	}
	if differ := r.mismatches(ctx, wanted, row); len(differ) > 0 {
		resp.Diagnostics.Append(r.setState(ctx, &resp.State, id, row, nil, plan[ATTR_NULL_FIELDS])...)
		resp.Diagnostics.AddError("Unable to update "+r.typeName(), fmt.Sprintf(
			"The API did not keep the configured values of these fields of row %d: %s. An API hook can change a value after a write.",
			id, strings.Join(fieldNames(differ), ", ")))
		return
	}
	resp.Diagnostics.Append(r.setState(ctx, &resp.State, id, row, wanted, plan[ATTR_NULL_FIELDS])...)
}

// Delete deletes the row, and accepts a 404. For an entity in the overlay's retain_on_destroy list, it only removes
// the resource from the state, and gives a warning.
func (r *entityResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	state, diags := r.values(ctx, req.State.Raw)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, diags := r.stateID(state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.model.Overlay.RetainsOnDestroy(r.entity.TerraformName) {
		resp.Diagnostics.AddWarning(
			r.typeName()+" stays in Balena",
			fmt.Sprintf("Terraform removed row %d of %s from the state only. Destroy does not delete this entity in Balena.",
				id, r.typeName()),
		)
		return
	}
	if !r.hasClient(&resp.Diagnostics) {
		return
	}
	tflog.Debug(ctx, "deleting row", map[string]any{"entity": r.entity.TerraformName, "id": id})
	if err := r.client.Delete(ctx, r.entity.TerraformName, id); err != nil && !pine.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete "+r.typeName(), err.Error())
	}
}

// ImportState starts the state from the numeric id of the row. Read fills in the other attributes.
func (r *entityResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid import ID",
			fmt.Sprintf("The import ID %q is not a number. Import a %s with the numeric id of its row.", req.ID, r.typeName()),
		)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(ATTR_ID), id)...)
}

func (r *entityResource) typeName() string {
	return TYPE_NAME_PREFIX + r.entity.TerraformName
}

func (r *entityResource) hasClient(diags *diag.Diagnostics) bool {
	if r.client == nil {
		diags.AddError(
			"Provider not configured",
			"The provider has no API client for "+r.typeName()+". Report this problem to the provider developers.",
		)
		return false
	}
	return true
}

func (r *entityResource) configurable(f model.Field) bool {
	a, ok := r.schema.Attributes[f.TerraformName]
	return ok && a.IsOptional()
}

// writable reports whether Terraform can write f. The model must list it as writable, and it must not be the id or
// an entry of the overlay's computed_only list.
func (r *entityResource) writable(f model.Field) bool {
	return f.Writable && f.TerraformName != ATTR_ID &&
		!r.model.Overlay.IsComputedOnly(r.entity.TerraformName, f.TerraformName)
}

func (r *entityResource) values(ctx context.Context, raw tftypes.Value) (map[string]attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	var attrs map[string]tftypes.Value
	if err := raw.As(&attrs); err != nil {
		diags.AddError("Unable to read the data of "+r.typeName(), err.Error())
		return nil, diags
	}
	out := make(map[string]attr.Value, len(r.schema.Attributes))
	for name, a := range r.schema.Attributes {
		t := a.GetType()
		tv, ok := attrs[name]
		if !ok {
			tv = tftypes.NewValue(t.TerraformType(ctx), nil)
		}
		v, err := t.ValueFromTerraform(ctx, tv)
		if err != nil {
			diags.AddAttributeError(path.Root(name), "Unable to read the data of "+r.typeName(), err.Error())
			continue
		}
		out[name] = v
	}
	return out, diags
}

// stateValue sets each attribute that values lacks to null.
func (r *entityResource) stateValue(ctx context.Context, values map[string]attr.Value) (tftypes.Value, error) {
	objType, ok := r.schema.Type().TerraformType(ctx).(tftypes.Object)
	if !ok {
		return tftypes.Value{}, fmt.Errorf("the schema of %s is not an object", r.typeName())
	}
	attrs := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, t := range objType.AttributeTypes {
		v, ok := values[name]
		if !ok || v == nil {
			attrs[name] = tftypes.NewValue(t, nil)
			continue
		}
		tv, err := v.ToTerraformValue(ctx)
		if err != nil {
			return tftypes.Value{}, fmt.Errorf("%s: %w", name, err)
		}
		attrs[name] = tv
	}
	if err := tftypes.ValidateValue(objType, attrs); err != nil {
		return tftypes.Value{}, err
	}
	return tftypes.NewValue(objType, attrs), nil
}

// setState writes a row to state. A field that the row lacks takes its value from keep, or else null, so that the
// state is fully known. If the state cannot be built, it keeps at least the id.
func (r *entityResource) setState(ctx context.Context, state *tfsdk.State, id int64, row map[string]any, keep []fieldValue, nullFields attr.Value) diag.Diagnostics {
	values, diags := r.rowValues(row)
	for _, k := range keep {
		if _, ok := values[k.field.TerraformName]; !ok {
			values[k.field.TerraformName] = k.value
		}
	}
	values[ATTR_ID] = types.Int64Value(id)
	values[ATTR_NULL_FIELDS] = nullFields
	raw, err := r.stateValue(ctx, values)
	if err != nil {
		diags.AddError("Unable to write the state of "+r.typeName(), err.Error())
		diags.Append(state.SetAttribute(ctx, path.Root(ATTR_ID), id)...)
		return diags
	}
	state.Raw = raw
	return diags
}

// rowValues skips the fields that the row lacks, so that setState can fill them.
func (r *entityResource) rowValues(row map[string]any) (map[string]attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	values := make(map[string]attr.Value, len(r.entity.Fields)+1)
	for _, f := range r.entity.Fields {
		raw, ok := row[f.APIName]
		if !ok {
			continue
		}
		v, err := toTerraform(r.entity.TerraformName, f, raw)
		if err != nil {
			diags.AddAttributeError(path.Root(f.TerraformName), "Unexpected value from the API", err.Error())
			continue
		}
		values[f.TerraformName] = v
	}
	return values, diags
}

// desired returns, in model order, each configured field with its planned value and each null_fields entry with
// null.
func (r *entityResource) desired(config, plan map[string]attr.Value) []fieldValue {
	nulls := r.nullFieldNames(plan[ATTR_NULL_FIELDS])
	var out []fieldValue
	for _, f := range r.entity.Fields {
		switch {
		case r.configurable(f) && !config[f.TerraformName].IsNull():
			out = append(out, fieldValue{field: f, value: plan[f.TerraformName]})
		case nulls[f.TerraformName]:
			out = append(out, fieldValue{field: f, value: nullOf(r.schema.Attributes[f.TerraformName].GetType())})
		}
	}
	return out
}

// nullFieldNames returns the known entries of a null_fields value that name a writable and nullable field.
// ValidateConfig reports the other entries.
func (r *entityResource) nullFieldNames(v attr.Value) map[string]bool {
	set, ok := v.(basetypes.SetValue)
	if !ok || set.IsNull() || set.IsUnknown() {
		return nil
	}
	out := map[string]bool{}
	for _, elem := range set.Elements() {
		s, ok := elem.(basetypes.StringValue)
		if !ok || s.IsNull() || s.IsUnknown() {
			continue
		}
		if f, found := r.entity.FieldByTerraformName(s.ValueString()); found && r.writable(f) && f.Nullable {
			out[f.TerraformName] = true
		}
	}
	return out
}

// mismatches returns the wanted values that differ in row. A field that the row lacks is not compared.
func (r *entityResource) mismatches(ctx context.Context, wanted []fieldValue, row map[string]any) []fieldValue {
	var out []fieldValue
	for _, w := range wanted {
		raw, ok := row[w.field.APIName]
		if !ok {
			continue
		}
		got, err := toTerraform(r.entity.TerraformName, w.field, raw)
		if err != nil || !sameValue(ctx, w.value, got) {
			out = append(out, w)
		}
	}
	return out
}

func (r *entityResource) readRow(ctx context.Context, id int64) (map[string]any, []string, error) {
	tflog.Debug(ctx, "reading row", map[string]any{"entity": r.entity.TerraformName, "id": id})
	var row map[string]any
	rejected, err := r.rejected.withReadFallback(ctx, r.client, r.entity, func(selectFields []string) error {
		var err error
		row, err = r.client.Get(ctx, r.entity.TerraformName, id, selectFields)
		return err
	})
	return row, rejected, err
}

func (r *entityResource) warnRejected(diags *diag.Diagnostics, apiNames []string) {
	if len(apiNames) > 0 {
		diags.AddWarning(rejectedWarning(r.typeName(), r.entity, apiNames))
	}
}

func (r *entityResource) stateID(values map[string]attr.Value) (int64, diag.Diagnostics) {
	var diags diag.Diagnostics
	id, ok := values[ATTR_ID].(basetypes.Int64Value)
	if !ok || id.IsNull() || id.IsUnknown() {
		diags.AddAttributeError(path.Root(ATTR_ID), "Missing id",
			"The state of this "+r.typeName()+" has no id. Remove the resource from the state, and import it again.")
		return 0, diags
	}
	return id.ValueInt64(), diags
}

func (r *entityResource) createdID(row map[string]any) (int64, error) {
	f := r.entity.FirstField()
	v, err := toTerraform(r.entity.TerraformName, f, row[f.APIName])
	if err != nil {
		return 0, err
	}
	id, ok := v.(basetypes.Int64Value)
	if !ok || id.IsNull() {
		return 0, errors.New("the API created a row, but its response has no id. If the row exists in Balena, import it")
	}
	return id.ValueInt64(), nil
}

func (r *entityResource) createFailed(diags *diag.Diagnostics, id int64, cause string) {
	diags.AddError(
		"Unable to finish creating "+r.typeName(),
		fmt.Sprintf("The API created row %d, but %s\n\nTerraform keeps the row in the state as tainted, and replaces it on the next apply.",
			id, cause),
	)
}

// createErrorDetail explains a failed POST. A 401 or a 403 means that the API does not let the key create this
// entity, so the user can only import a row. A server or network error can occur after the API created the row, and
// the client does not send a POST again for these errors, so the user must look for the row.
func (r *entityResource) createErrorDetail(err error) string {
	var perr *pine.Error
	isAPIError := errors.As(err, &perr)
	switch {
	case isAPIError && (perr.StatusCode == http.StatusUnauthorized || perr.StatusCode == http.StatusForbidden):
		return fmt.Sprintf("The API refused to create the row: %s\n\nThe API key cannot create this entity, "+
			"or this entity can only be imported.\n\n%s", err, importAdvice(r.typeName()))
	case !isAPIError || perr.StatusCode >= http.StatusInternalServerError:
		return fmt.Sprintf("%s\n\nThis error can occur after the API created the row. The provider does not send the "+
			"POST again, because a second POST can create a second row. If the row exists in Balena, import it.\n\n%s",
			err, importAdvice(r.typeName()))
	}
	return err.Error()
}

func importAdvice(typeName string) string {
	return "To manage a row that exists, import it with its numeric id. For example:\n\n" +
		"import {\n" +
		"  to = " + typeName + ".example\n" +
		"  id = data." + typeName + ".example.id\n" +
		"}"
}

func requestBody(values []fieldValue) (map[string]any, error) {
	body := make(map[string]any, len(values))
	for _, v := range values {
		apiValue, err := toAPI(v.field, v.value)
		if err != nil {
			return nil, err
		}
		body[v.field.APIName] = apiValue
	}
	return body, nil
}

func fieldNames(values []fieldValue) []string {
	names := make([]string, len(values))
	for i, v := range values {
		names[i] = v.field.TerraformName
	}
	return names
}

// sameValue compares two values of one attribute. Timestamps and JSON compare by meaning, as the framework does when
// it keeps a planned value.
func sameValue(ctx context.Context, a, b attr.Value) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if a.Equal(b) {
		return true
	}
	if a.IsNull() || a.IsUnknown() || b.IsNull() || b.IsUnknown() {
		return false
	}
	semantic, ok := a.(basetypes.StringValuableWithSemanticEquals)
	if !ok {
		return false
	}
	other, ok := b.(basetypes.StringValuable)
	if !ok {
		return false
	}
	equal, diags := semantic.StringSemanticEquals(ctx, other)
	return equal && !diags.HasError()
}
