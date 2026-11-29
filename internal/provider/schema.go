package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
)

const (
	// ATTR_NULL_FIELDS is the resource attribute that lists the fields to send as null.
	ATTR_NULL_FIELDS = "null_fields"
	// ATTR_FILTER is the data source attribute that matches fields by value.
	ATTR_FILTER = "filter"
	// ATTR_ODATA_FILTER is the data source attribute that holds a raw OData filter.
	ATTR_ODATA_FILTER = "odata_filter"
	// ATTR_SELECT is the data source attribute that limits the fields that the API returns.
	ATTR_SELECT = "select"

	// API_REFERENCE_NOTE ends every resource and data source description.
	API_REFERENCE_NOTE = "See the Balena API reference: https://docs.balena.io/reference/api/resources"
)

// codeSpan puts an entity name in a Markdown code span. In the docs, Prettier changes a name such as
// application__has__env_var_name to bold text. A code span keeps the name literal.
func codeSpan(name string) string {
	return "`" + name + "`"
}

func fieldDescription(e model.Entity, f model.Field) string {
	parts := []string{f.DeclaredType + "."}
	if f.Nullable {
		parts = append(parts, "Nullable.")
	}
	if !f.Writable {
		parts = append(parts, "Read-only.")
	}
	if len(f.Enum) > 0 {
		parts = append(parts, "One of: "+strings.Join(f.Enum, ", ")+".")
	}
	if f.Reference != "" {
		parts = append(parts, "References "+codeSpan(f.Reference)+".")
	}
	if f.APIName != f.TerraformName {
		parts = append(parts, "API name: "+f.APIName+".")
	}
	return strings.Join(parts, " ")
}

// describeField adds the overlay rule to fieldDescription, which has no access to the overlay.
func describeField(e model.Entity, f model.Field, m *model.Model) string {
	d := fieldDescription(e, f)
	if f.Writable && m.Overlay.IsComputedOnly(e.TerraformName, f.TerraformName) {
		d += " Read-only."
	}
	return d
}

func resourceSchema(e model.Entity, m *model.Model) rschema.Schema {
	attrs := make(map[string]rschema.Attribute, len(e.Fields)+1)
	for _, f := range e.Fields {
		attrs[f.TerraformName] = resourceAttribute(e, f, m)
	}
	attrs[ATTR_NULL_FIELDS] = rschema.SetAttribute{
		Optional:    true,
		ElementType: types.StringType,
		Description: "Names of fields to set to null in the API.",
	}
	return rschema.Schema{
		Version:     m.SchemaVersion(e.TerraformName),
		Description: "Manages a Balena " + codeSpan(e.Name) + ". " + API_REFERENCE_NOTE,
		Attributes:  attrs,
	}
}

func resourceAttribute(e model.Entity, f model.Field, m *model.Model) rschema.Attribute {
	desc := describeField(e, f, m)
	sensitive := model.IsSensitive(f, e.TerraformName, m.Overlay)
	computedOnly := f.TerraformName == "id" || isReadOnly(e, f, m)
	optional := !computedOnly
	var stringValidators []validator.String
	if len(f.Enum) > 0 {
		stringValidators = append(stringValidators, stringvalidator.OneOf(f.Enum...))
	}

	switch f.Kind {
	case model.KIND_INTEGER:
		a := rschema.Int64Attribute{Description: desc, Optional: optional, Computed: true, Sensitive: sensitive}
		if f.TerraformName == "id" {
			a.PlanModifiers = []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}
		}
		return a
	case model.KIND_FLOAT:
		return rschema.Float64Attribute{Description: desc, Optional: optional, Computed: true, Sensitive: sensitive}
	case model.KIND_BOOLEAN:
		return rschema.BoolAttribute{Description: desc, Optional: optional, Computed: true, Sensitive: sensitive}
	case model.KIND_DATETIME:
		return rschema.StringAttribute{CustomType: DateTimeType{}, Description: desc, Optional: optional, Computed: true, Sensitive: sensitive}
	case model.KIND_JSON:
		a := rschema.StringAttribute{CustomType: jsontypes.NormalizedType{}, Description: desc, Optional: optional, Computed: true, Sensitive: sensitive}
		if optional {
			a.Validators = []validator.String{jsonNullValidator{nullable: f.Nullable}}
		}
		return a
	case model.KIND_WEBRESOURCE:
		return rschema.ObjectAttribute{AttributeTypes: WEBRESOURCE_ATTR_TYPES, Description: desc, Computed: true, Sensitive: sensitive}
	default:
		return rschema.StringAttribute{Description: desc, Optional: optional, Computed: true, Sensitive: sensitive, Validators: stringValidators}
	}
}

// jsonNullValidator refuses the JSON literal null in a JSON attribute. The API stores null, and the provider reads
// a null field as a Terraform null, so the apply fails and Terraform taints the resource.
type jsonNullValidator struct {
	nullable bool
}

func (v jsonNullValidator) Description(context.Context) string {
	return "value must not be the JSON literal null"
}

func (v jsonNullValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v jsonNullValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var decoded any
	if err := json.Unmarshal([]byte(req.ConfigValue.ValueString()), &decoded); err != nil || decoded != nil {
		return
	}
	detail := "The value is the JSON literal null, and the API does not accept null for this field. " +
		"Set a JSON value, or remove the attribute from the configuration."
	if v.nullable {
		detail = fmt.Sprintf("The value is the JSON literal null. To set the field to null, remove the attribute "+
			"from the configuration and add %q to %s.", req.Path.String(), ATTR_NULL_FIELDS)
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON value", detail)
}

func dataSourceSchema(e model.Entity, m *model.Model) dschema.Schema {
	attrs := make(map[string]dschema.Attribute, len(e.Fields)+3)
	for _, f := range e.Fields {
		attrs[f.TerraformName] = dataSourceAttribute(e, f, m)
	}
	attrs[ATTR_FILTER] = dschema.MapAttribute{
		Optional:    true,
		ElementType: types.StringType,
		Description: "Field values that the object must match.",
	}
	attrs[ATTR_ODATA_FILTER] = dschema.StringAttribute{
		Optional:    true,
		Description: "A raw OData $filter expression.",
	}
	attrs[ATTR_SELECT] = dschema.SetAttribute{
		Optional:    true,
		ElementType: types.StringType,
		Description: "Names of the fields to read from the API.",
	}
	return dschema.Schema{
		Description: "Reads a Balena " + codeSpan(e.Name) + ". " + API_REFERENCE_NOTE,
		Attributes:  attrs,
	}
}

func dataSourceAttribute(e model.Entity, f model.Field, m *model.Model) dschema.Attribute {
	desc := describeField(e, f, m)
	sensitive := model.IsSensitive(f, e.TerraformName, m.Overlay)
	isID := f.TerraformName == "id"

	switch f.Kind {
	case model.KIND_INTEGER:
		return dschema.Int64Attribute{Description: desc, Optional: isID, Computed: true, Sensitive: sensitive}
	case model.KIND_FLOAT:
		return dschema.Float64Attribute{Description: desc, Computed: true, Sensitive: sensitive}
	case model.KIND_BOOLEAN:
		return dschema.BoolAttribute{Description: desc, Computed: true, Sensitive: sensitive}
	case model.KIND_DATETIME:
		return dschema.StringAttribute{CustomType: DateTimeType{}, Description: desc, Computed: true, Sensitive: sensitive}
	case model.KIND_JSON:
		return dschema.StringAttribute{CustomType: jsontypes.NormalizedType{}, Description: desc, Computed: true, Sensitive: sensitive}
	case model.KIND_WEBRESOURCE:
		return dschema.ObjectAttribute{AttributeTypes: WEBRESOURCE_ATTR_TYPES, Description: desc, Computed: true, Sensitive: sensitive}
	default:
		return dschema.StringAttribute{Description: desc, Computed: true, Sensitive: sensitive}
	}
}

func isReadOnly(e model.Entity, f model.Field, m *model.Model) bool {
	return !f.Writable || m.Overlay.IsComputedOnly(e.TerraformName, f.TerraformName)
}
