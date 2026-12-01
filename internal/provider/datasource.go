package provider

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
	"github.com/alchemaxinc/terraform-provider-balena/internal/pine"
)

var _ datasource.DataSourceWithConfigure = (*entityDataSource)(nil)

// entityDataSource reads one row of an entity of the model through Pine.
type entityDataSource struct {
	entity   model.Entity
	model    *model.Model
	schema   dschema.Schema
	rejected *rejectedFields
	client   *pine.Client
}

// newEntityDataSource returns the constructor of the data source for e. The data source shares rejected with the
// resources of the provider, so that the provider probes each entity one time at most.
func newEntityDataSource(e model.Entity, m *model.Model, rejected *rejectedFields) func() datasource.DataSource {
	s := dataSourceSchema(e, m)
	return func() datasource.DataSource {
		return &entityDataSource{entity: e, model: m, schema: s, rejected: rejected}
	}
}

// Metadata gives the data source the type name of its entity.
func (d *entityDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = d.typeName()
}

// Schema returns the schema that the model gives for the entity.
func (d *entityDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = d.schema
}

// Configure takes the Pine client of the provider. The provider data is nil when Terraform validates the
// configuration before it configures the provider.
func (d *entityDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*pine.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data",
			fmt.Sprintf("The provider gave %T to %s, not a *pine.Client. Report this problem to the provider developers.",
				req.ProviderData, d.typeName()),
		)
		return
	}
	d.client = c
}

// Read finds one row with the id, the filter or the odata_filter of the configuration, and sets all the attributes
// from it.
func (d *entityDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError(
			"Provider not configured",
			"The provider has no API client for "+d.typeName()+". Report this problem to the provider developers.",
		)
		return
	}
	config, diags := d.values(ctx, req.Config.Raw)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	wanted, err := d.selectedFields(config[ATTR_SELECT])
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root(ATTR_SELECT), "Invalid select", err.Error())
		return
	}
	lookup, err := d.lookup(config)
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration of "+d.typeName(), err.Error())
		return
	}

	tflog.Debug(ctx, "reading data source", map[string]any{"entity": d.entity.TerraformName, "selector": lookup.kind})
	var row map[string]any
	rejected, err := d.rejected.withReadFallback(ctx, d.client, d.entity, func(offered []string) error {
		var fetchErr error
		row, fetchErr = lookup.fetch(ctx, d.client, d.entity.TerraformName, d.selectList(offered, wanted))
		return fetchErr
	})
	if len(rejected) > 0 {
		resp.Diagnostics.AddWarning(rejectedWarning(d.typeName(), d.entity, rejected))
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+d.typeName(), err.Error())
		return
	}

	values, diags := d.rowValues(row, wanted)
	resp.Diagnostics.Append(diags...)
	if id, ok := lookup.id(); ok {
		if _, found := values[ATTR_ID]; !found {
			values[ATTR_ID] = types.Int64Value(id)
		}
	}
	for _, name := range []string{ATTR_FILTER, ATTR_ODATA_FILTER, ATTR_SELECT} {
		values[name] = config[name]
	}
	raw, err := d.stateValue(ctx, values)
	if err != nil {
		resp.Diagnostics.AddError("Unable to write the state of "+d.typeName(), err.Error())
		return
	}
	resp.State.Raw = raw
}

func (d *entityDataSource) typeName() string {
	return TYPE_NAME_PREFIX + d.entity.TerraformName
}

func (d *entityDataSource) values(ctx context.Context, raw tftypes.Value) (map[string]attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	var attrs map[string]tftypes.Value
	if err := raw.As(&attrs); err != nil {
		diags.AddError("Unable to read the configuration of "+d.typeName(), err.Error())
		return nil, diags
	}
	out := make(map[string]attr.Value, len(d.schema.Attributes))
	for name, a := range d.schema.Attributes {
		t := a.GetType()
		tv, ok := attrs[name]
		if !ok {
			tv = tftypes.NewValue(t.TerraformType(ctx), nil)
		}
		v, err := t.ValueFromTerraform(ctx, tv)
		if err != nil {
			diags.AddAttributeError(path.Root(name), "Unable to read the configuration of "+d.typeName(), err.Error())
			continue
		}
		out[name] = v
	}
	return out, diags
}

func (d *entityDataSource) stateValue(ctx context.Context, values map[string]attr.Value) (tftypes.Value, error) {
	objType, ok := d.schema.Type().TerraformType(ctx).(tftypes.Object)
	if !ok {
		return tftypes.Value{}, fmt.Errorf("the schema of %s is not an object", d.typeName())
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

// rowValues converts the fields of the row. When wanted is not nil, a field outside it stays null, even if the API
// returned it. The id always comes from the row, because it is the key of the data source.
func (d *entityDataSource) rowValues(row map[string]any, wanted []string) (map[string]attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	values := make(map[string]attr.Value, len(d.entity.Fields)+3)
	for _, f := range d.entity.Fields {
		raw, ok := row[f.APIName]
		if !ok || (wanted != nil && f.TerraformName != ATTR_ID && !slices.Contains(wanted, f.APIName)) {
			continue
		}
		v, err := toTerraform(d.entity.TerraformName, f, raw)
		if err != nil {
			diags.AddAttributeError(path.Root(f.TerraformName), "Unexpected value from the API", err.Error())
			continue
		}
		values[f.TerraformName] = v
	}
	return values, diags
}

// selectedFields returns the API names that the select attribute names, or nil when it is not set.
func (d *entityDataSource) selectedFields(v attr.Value) ([]string, error) {
	set, ok := v.(basetypes.SetValue)
	if !ok || set.IsNull() || set.IsUnknown() {
		return nil, nil
	}
	out := []string{}
	for _, elem := range set.Elements() {
		s, ok := elem.(basetypes.StringValue)
		if !ok || s.IsNull() || s.IsUnknown() {
			continue
		}
		f, found := d.entity.FieldByTerraformName(s.ValueString())
		if !found {
			return nil, fmt.Errorf("%s has no field %q", d.entity.TerraformName, s.ValueString())
		}
		out = append(out, f.APIName)
	}
	return out, nil
}

// selectList returns the API names to $select: the offered fields that the user asked for, and the id. The id is
// the key of the data source, so the list always has it. The API returns the default view for an empty $select, so
// with no field left, selectList selects the first field.
func (d *entityDataSource) selectList(offered, wanted []string) []string {
	fields := narrow(offered, wanted)
	first := d.entity.FirstField().APIName
	if len(fields) == 0 || (d.entity.HasID() && !slices.Contains(fields, first)) {
		fields = append([]string{first}, fields...)
	}
	return fields
}

// narrow keeps the offered fields that the user asked for. A nil wanted keeps all of them.
func narrow(offered, wanted []string) []string {
	if wanted == nil {
		return offered
	}
	out := make([]string, 0, len(wanted))
	for _, name := range offered {
		if slices.Contains(wanted, name) {
			out = append(out, name)
		}
	}
	return out
}

// lookup is the one way that a configuration finds its row. Its errors name the fields of a filter, but never the
// values, because a value can be a secret.
type lookup struct {
	kind   string
	entity string
	rowID  *int64
	filter string
	keys   []string
}

func (l lookup) id() (int64, bool) {
	if l.rowID == nil {
		return 0, false
	}
	return *l.rowID, true
}

func (l lookup) fetch(ctx context.Context, c *pine.Client, resource string, selectFields []string) (map[string]any, error) {
	if l.rowID != nil {
		return c.Get(ctx, resource, *l.rowID, selectFields)
	}
	rows, err := c.List(ctx, resource, pine.Query{Filter: l.filter, Select: selectFields, Top: 2})
	if err != nil {
		return nil, err
	}
	switch len(rows) {
	case 0:
		return nil, fmt.Errorf("no %s matched %s", l.entity, l.selector())
	case 1:
		return rows[0], nil
	}
	return nil, fmt.Errorf("more than one %s matched %s. Make the filter match one row", l.entity, l.selector())
}

func (l lookup) selector() string {
	if l.kind == ATTR_FILTER {
		return "the " + ATTR_FILTER + " on " + strings.Join(l.keys, ", ")
	}
	return "the " + l.kind
}

// lookup checks that exactly one selector is set, and builds the query for it.
func (d *entityDataSource) lookup(config map[string]attr.Value) (lookup, error) {
	l := lookup{entity: d.entity.TerraformName}
	var set []string
	var id basetypes.Int64Value
	if v, ok := config[ATTR_ID].(basetypes.Int64Value); ok && !v.IsNull() {
		id = v
		set = append(set, ATTR_ID)
	}
	filter, hasFilter := config[ATTR_FILTER].(basetypes.MapValue)
	if hasFilter && !filter.IsNull() {
		set = append(set, ATTR_FILTER)
	}
	odata, hasOData := config[ATTR_ODATA_FILTER].(basetypes.StringValue)
	if hasOData && !odata.IsNull() {
		set = append(set, ATTR_ODATA_FILTER)
	}
	if len(set) != 1 {
		return l, fmt.Errorf("set exactly one of the attributes %s of %s. The configuration sets %d",
			selectorNames(d.entity), d.typeName(), len(set))
	}

	l.kind = set[0]
	switch l.kind {
	case ATTR_ID:
		n := id.ValueInt64()
		l.rowID = &n
	case ATTR_ODATA_FILTER:
		l.filter = odata.ValueString()
	default:
		elems := filter.Elements()
		if len(elems) == 0 {
			return l, fmt.Errorf("%s must name at least one field of %s", ATTR_FILTER, d.entity.TerraformName)
		}
		l.keys = slices.Sorted(maps.Keys(elems))
		terms, err := d.filterTerms(l.keys, elems)
		if err != nil {
			return l, err
		}
		l.filter = pine.And(terms...)
	}
	return l, nil
}

// selectors lists the attributes that select the object. An entity without an id has no id selector.
func selectors(e model.Entity) []string {
	if e.HasID() {
		return []string{ATTR_ID, ATTR_FILTER, ATTR_ODATA_FILTER}
	}
	return []string{ATTR_FILTER, ATTR_ODATA_FILTER}
}

func selectorNames(e model.Entity) string {
	return joinNames(selectors(e))
}

func (d *entityDataSource) filterTerms(keys []string, elems map[string]attr.Value) ([]string, error) {
	terms := make([]string, 0, len(keys))
	for _, key := range keys {
		f, ok := d.entity.FieldByTerraformName(key)
		if !ok {
			return nil, fmt.Errorf("%s has no field %q to filter by", d.entity.TerraformName, key)
		}
		s, ok := elems[key].(basetypes.StringValue)
		if !ok || s.IsNull() || s.IsUnknown() {
			return nil, fmt.Errorf("the filter value of %q is not a known string", key)
		}
		v, err := filterValue(f, s.ValueString())
		if err != nil {
			return nil, err
		}
		terms = append(terms, pine.Eq(f.APIName, v))
	}
	return terms, nil
}

func filterValue(f model.Field, s string) (any, error) {
	var v any
	var err error
	switch f.Kind {
	case model.KIND_INTEGER:
		v, err = strconv.ParseInt(s, 10, 64)
	case model.KIND_FLOAT:
		v, err = strconv.ParseFloat(s, 64)
	case model.KIND_BOOLEAN:
		v, err = strconv.ParseBool(s)
	default:
		return s, nil
	}
	if err != nil {
		// A filter value can be a secret, so the message leaves out the value and the parse error, which repeats it.
		return nil, fmt.Errorf("the filter value of %q is not a valid %s", f.TerraformName, strings.ToLower(f.Kind))
	}
	return v, nil
}
