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
)

// codeSpan puts a name or a literal value in a Markdown code span. In the docs, Prettier changes a name such as
// application__has__env_var_name to bold text. A code span keeps the name literal.
func codeSpan(name string) string {
	return "`" + name + "`"
}

// description is one schema description as plain text and as Markdown. Only Markdown can hold the relative links
// between the pages of the docs.
type description struct {
	plain, markdown string
}

// add appends a sentence that is the same in both forms.
func (d *description) add(sentence string) {
	d.addEach(sentence, sentence)
}

func (d *description) addEach(plain, markdown string) {
	d.plain = strings.TrimSpace(d.plain + " " + plain)
	d.markdown = strings.TrimSpace(d.markdown + " " + markdown)
}

// docsPath is the path of the page of an entity, relative to another page of the docs.
func docsPath(e model.Entity) string {
	if e.IsResource() {
		return "../resources/" + e.TerraformName
	}
	return "../data-sources/" + e.TerraformName
}

func fieldDescription(f model.Field, m *model.Model) description {
	var d description
	switch {
	case f.TerraformName == ATTR_ID:
		d.add("ID of the object.")
	case f.Reference != "":
		if target, ok := m.EntityByName(f.Reference); ok {
			name := TYPE_NAME_PREFIX + target.TerraformName
			d.addEach("ID of a "+name+".", "ID of a ["+codeSpan(name)+"]("+docsPath(target)+").")
		} else {
			d.add("ID of a " + codeSpan(f.Reference) + ".")
		}
	case f.Kind == model.KIND_DATETIME:
		d.add("RFC 3339 timestamp.")
	case f.Kind == model.KIND_JSON:
		d.add("JSON text.")
	}
	if f.Nullable {
		d.add("Can be null.")
	}
	if len(f.Enum) > 0 {
		spans := make([]string, len(f.Enum))
		for i, v := range f.Enum {
			spans[i] = codeSpan(v)
		}
		d.addEach("One of: "+strings.Join(f.Enum, ", ")+".", "One of: "+strings.Join(spans, ", ")+".")
	}
	if f.APIName != f.TerraformName {
		d.addEach("API name: "+f.APIName+".", "API name: "+codeSpan(f.APIName)+".")
	}
	return d
}

// entityDescription starts with the first sentence of a resource or data source description, and ends with the link
// to the page of the entity in the Balena API reference.
func entityDescription(e model.Entity, first string, more ...string) description {
	d := description{plain: first, markdown: first}
	for _, sentence := range more {
		d.add(sentence)
	}
	if e.DocsURL != "" {
		d.addEach("Balena API reference: "+e.DocsURL, "See the [Balena API reference]("+e.DocsURL+").")
	}
	return d
}

func resourceDescription(e model.Entity, m *model.Model) description {
	var more []string
	if m.Overlay.IsImportOnly(e.TerraformName) {
		more = append(more, "Terraform cannot create this object. Import an existing object.")
	}
	if m.Overlay.RetainsOnDestroy(e.TerraformName) {
		more = append(more, "Destroy removes the object from the Terraform state only. The object stays in Balena.")
	}
	return entityDescription(e, "Manages a Balena "+codeSpan(e.Name)+".", more...)
}

func dataSourceDescription(e model.Entity) description {
	names := make([]string, 0, 3)
	for _, n := range selectors(e) {
		names = append(names, codeSpan(n))
	}
	return entityDescription(e, "Reads one Balena "+codeSpan(e.Name)+".",
		"Set exactly one of "+joinNames(names)+". The lookup must find exactly one object.")
}

// joinNames joins names as a list in a sentence, for example "a, b and c".
func joinNames(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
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
	d := resourceDescription(e, m)
	return rschema.Schema{
		Version:             m.SchemaVersion,
		Description:         d.plain,
		MarkdownDescription: d.markdown,
		Attributes:          attrs,
	}
}

func resourceAttribute(e model.Entity, f model.Field, m *model.Model) rschema.Attribute {
	d := fieldDescription(f, m)
	desc, md := d.plain, d.markdown
	sensitive := model.IsSensitive(f, e.TerraformName, m.Overlay)
	computedOnly := f.TerraformName == "id" || isReadOnly(e, f, m)
	optional := !computedOnly
	var stringValidators []validator.String
	if len(f.Enum) > 0 {
		stringValidators = append(stringValidators, stringvalidator.OneOf(f.Enum...))
	}

	switch f.Kind {
	case model.KIND_INTEGER:
		a := rschema.Int64Attribute{Description: desc, MarkdownDescription: md, Optional: optional, Computed: true, Sensitive: sensitive}
		if f.TerraformName == "id" {
			a.PlanModifiers = []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}
		}
		return a
	case model.KIND_FLOAT:
		return rschema.Float64Attribute{Description: desc, MarkdownDescription: md, Optional: optional, Computed: true, Sensitive: sensitive}
	case model.KIND_BOOLEAN:
		return rschema.BoolAttribute{Description: desc, MarkdownDescription: md, Optional: optional, Computed: true, Sensitive: sensitive}
	case model.KIND_DATETIME:
		return rschema.StringAttribute{CustomType: DateTimeType{}, Description: desc, MarkdownDescription: md, Optional: optional, Computed: true, Sensitive: sensitive}
	case model.KIND_JSON:
		a := rschema.StringAttribute{CustomType: jsontypes.NormalizedType{}, Description: desc, MarkdownDescription: md, Optional: optional, Computed: true, Sensitive: sensitive}
		if optional {
			a.Validators = []validator.String{jsonNullValidator{nullable: f.Nullable}}
		}
		return a
	case model.KIND_WEBRESOURCE:
		return rschema.ObjectAttribute{AttributeTypes: WEBRESOURCE_ATTR_TYPES, Description: desc, MarkdownDescription: md, Computed: true, Sensitive: sensitive}
	default:
		return rschema.StringAttribute{Description: desc, MarkdownDescription: md, Optional: optional, Computed: true, Sensitive: sensitive, Validators: stringValidators}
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
		Optional:            true,
		Description:         "A raw OData $filter expression.",
		MarkdownDescription: "A raw OData `$filter` expression.",
	}
	attrs[ATTR_SELECT] = dschema.SetAttribute{
		Optional:    true,
		ElementType: types.StringType,
		Description: "Names of the fields to read from the API.",
	}
	d := dataSourceDescription(e)
	return dschema.Schema{
		Description:         d.plain,
		MarkdownDescription: d.markdown,
		Attributes:          attrs,
	}
}

func dataSourceAttribute(e model.Entity, f model.Field, m *model.Model) dschema.Attribute {
	d := fieldDescription(f, m)
	sensitive := model.IsSensitive(f, e.TerraformName, m.Overlay)
	isID := f.TerraformName == "id"
	if isID {
		d = description{}
		d.add("ID of the object to read.")
	}
	desc, md := d.plain, d.markdown

	switch f.Kind {
	case model.KIND_INTEGER:
		return dschema.Int64Attribute{Description: desc, MarkdownDescription: md, Optional: isID, Computed: true, Sensitive: sensitive}
	case model.KIND_FLOAT:
		return dschema.Float64Attribute{Description: desc, MarkdownDescription: md, Computed: true, Sensitive: sensitive}
	case model.KIND_BOOLEAN:
		return dschema.BoolAttribute{Description: desc, MarkdownDescription: md, Computed: true, Sensitive: sensitive}
	case model.KIND_DATETIME:
		return dschema.StringAttribute{CustomType: DateTimeType{}, Description: desc, MarkdownDescription: md, Computed: true, Sensitive: sensitive}
	case model.KIND_JSON:
		return dschema.StringAttribute{CustomType: jsontypes.NormalizedType{}, Description: desc, MarkdownDescription: md, Computed: true, Sensitive: sensitive}
	case model.KIND_WEBRESOURCE:
		return dschema.ObjectAttribute{AttributeTypes: WEBRESOURCE_ATTR_TYPES, Description: desc, MarkdownDescription: md, Computed: true, Sensitive: sensitive}
	default:
		return dschema.StringAttribute{Description: desc, MarkdownDescription: md, Computed: true, Sensitive: sensitive}
	}
}

func isReadOnly(e model.Entity, f model.Field, m *model.Model) bool {
	return !f.Writable || m.Overlay.IsComputedOnly(e.TerraformName, f.TerraformName)
}
