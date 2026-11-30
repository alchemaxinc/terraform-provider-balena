//go:build !integration

package provider

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
	"github.com/alchemaxinc/terraform-provider-balena/internal/pine"
	"github.com/alchemaxinc/terraform-provider-balena/internal/pine/pinetest"
)

// testEngineProvider serves one generic resource for each writable entity of the model, with a Pine client for the
// fake server at url. It replaces the real provider in tests until the real provider uses the engine.
type testEngineProvider struct {
	url      string
	model    *model.Model
	rejected *rejectedFields
}

func newTestEngineProvider(url string, m *model.Model) func() provider.Provider {
	return func() provider.Provider {
		return &testEngineProvider{url: url, model: m, rejected: &rejectedFields{}}
	}
}

func (p *testEngineProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "balena"
	resp.Version = "test"
}

func (p *testEngineProvider) Schema(context.Context, provider.SchemaRequest, *provider.SchemaResponse) {
}

func (p *testEngineProvider) Configure(_ context.Context, _ provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	c := pine.New(p.url, p.model.Source.APIVersion, "test-token", "terraform-provider-balena/test", pine.WithMaxRetries(0))
	resp.ResourceData = c
	resp.DataSourceData = c
}

func (p *testEngineProvider) Resources(context.Context) []func() resource.Resource {
	var out []func() resource.Resource
	for _, e := range p.model.Entities {
		if e.IsResource() {
			out = append(out, newEntityResource(e, p.model, p.rejected))
		}
	}
	return out
}

func (p *testEngineProvider) DataSources(context.Context) []func() datasource.DataSource {
	var out []func() datasource.DataSource
	for _, e := range p.model.Entities {
		out = append(out, newEntityDataSource(e, p.model, p.rejected))
	}
	return out
}

// diagnosticLog keeps the diagnostics of resource calls, because terraform-plugin-testing does not give a test the
// warnings of a run.
type diagnosticLog struct {
	mu    sync.Mutex
	diags []*tfprotov6.Diagnostic
}

func (l *diagnosticLog) add(diags []*tfprotov6.Diagnostic) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.diags = append(l.diags, diags...)
}

func (l *diagnosticLog) warnings() []string {
	return l.messages(tfprotov6.DiagnosticSeverityWarning)
}

func (l *diagnosticLog) errors() []string {
	return l.messages(tfprotov6.DiagnosticSeverityError)
}

func (l *diagnosticLog) messages(severity tfprotov6.DiagnosticSeverity) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, d := range l.diags {
		if d.Severity == severity {
			out = append(out, d.Summary+": "+d.Detail)
		}
	}
	return out
}

// recordingServer sends every call to the provider server, and keeps the diagnostics of the resource and data source calls.
type recordingServer struct {
	tfprotov6.ProviderServer
	log *diagnosticLog
}

func (s recordingServer) ReadResource(ctx context.Context, req *tfprotov6.ReadResourceRequest) (*tfprotov6.ReadResourceResponse, error) {
	resp, err := s.ProviderServer.ReadResource(ctx, req)
	if resp != nil {
		s.log.add(resp.Diagnostics)
	}
	return resp, err
}

func (s recordingServer) PlanResourceChange(ctx context.Context, req *tfprotov6.PlanResourceChangeRequest) (*tfprotov6.PlanResourceChangeResponse, error) {
	resp, err := s.ProviderServer.PlanResourceChange(ctx, req)
	if resp != nil {
		s.log.add(resp.Diagnostics)
	}
	return resp, err
}

func (s recordingServer) ApplyResourceChange(ctx context.Context, req *tfprotov6.ApplyResourceChangeRequest) (*tfprotov6.ApplyResourceChangeResponse, error) {
	resp, err := s.ProviderServer.ApplyResourceChange(ctx, req)
	if resp != nil {
		s.log.add(resp.Diagnostics)
	}
	return resp, err
}

func (s recordingServer) ImportResourceState(ctx context.Context, req *tfprotov6.ImportResourceStateRequest) (*tfprotov6.ImportResourceStateResponse, error) {
	resp, err := s.ProviderServer.ImportResourceState(ctx, req)
	if resp != nil {
		s.log.add(resp.Diagnostics)
	}
	return resp, err
}

func (s recordingServer) ReadDataSource(ctx context.Context, req *tfprotov6.ReadDataSourceRequest) (*tfprotov6.ReadDataSourceResponse, error) {
	resp, err := s.ProviderServer.ReadDataSource(ctx, req)
	if resp != nil {
		s.log.add(resp.Diagnostics)
	}
	return resp, err
}

// engineFixture is a fake Pine server built from the embedded model. It holds an organization and a device type,
// because an application refers to both.
type engineFixture struct {
	t          *testing.T
	model      *model.Model
	srv        *pinetest.Server
	log        *diagnosticLog
	org        int64
	deviceType int64
}

func newEngineFixture(t *testing.T) *engineFixture {
	t.Helper()
	m, err := model.Load()
	if err != nil {
		t.Fatal(err)
	}
	srv := pinetest.FromModel(t, m)
	return &engineFixture{
		t:          t,
		model:      m,
		srv:        srv,
		log:        &diagnosticLog{},
		org:        srv.Seed("organization", map[string]any{"name": "Acme", "handle": "acme"}),
		deviceType: srv.Seed("device_type", map[string]any{"slug": "raspberrypi5", "name": "Raspberry Pi 5"}),
	}
}

// factories returns a new provider for each Terraform command, as Terraform starts a new provider process for each
// command.
func (f *engineFixture) factories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"balena": func() (tfprotov6.ProviderServer, error) {
			server, err := providerserver.NewProtocol6WithError(newTestEngineProvider(f.srv.URL, f.model)())()
			if err != nil {
				return nil, err
			}
			return recordingServer{ProviderServer: server, log: f.log}, nil
		},
	}
}

func (f *engineFixture) warned(substr string) bool {
	return slices.ContainsFunc(f.log.warnings(), func(w string) bool { return strings.Contains(w, substr) })
}

func (f *engineFixture) entity(name string) model.Entity {
	f.t.Helper()
	for _, e := range f.model.Entities {
		if e.TerraformName == name {
			return e
		}
	}
	f.t.Fatalf("the model has no entity %q", name)
	return model.Entity{}
}

func (f *engineFixture) client() *pine.Client {
	return pine.New(f.srv.URL, f.model.Source.APIVersion, "test-token", "pinetest-client", pine.WithMaxRetries(0))
}

func (f *engineFixture) seedApplication() int64 {
	return f.srv.Seed("application", map[string]any{
		"app_name":            "fleet",
		"organization":        f.org,
		"is_for__device_type": f.deviceType,
	})
}

func (f *engineFixture) seedDevice() int64 {
	return f.srv.Seed("device", map[string]any{
		"uuid":                    "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4",
		"device_name":             "kiosk",
		"belongs_to__application": f.seedApplication(),
		"is_of__device_type":      f.deviceType,
	})
}

// patchExternally changes a row as another API client does, outside Terraform.
func (f *engineFixture) patchExternally(entity string, id int64, body map[string]any) {
	f.t.Helper()
	if err := f.client().Patch(context.Background(), entity, id, body); err != nil {
		f.t.Fatal(err)
	}
}

func (f *engineFixture) deleteExternally(entity string, id int64) {
	f.t.Helper()
	if err := f.client().Delete(context.Background(), entity, id); err != nil {
		f.t.Fatal(err)
	}
}

func (f *engineFixture) onlyRowID(entity string) int64 {
	f.t.Helper()
	rows := f.srv.Rows(entity)
	if len(rows) != 1 {
		f.t.Fatalf("%s has %d rows, want 1", entity, len(rows))
	}
	return rows[0]["id"].(int64)
}

func (f *engineFixture) configure(entity string, providerData any) (*entityResource, diag.Diagnostics) {
	r := newEntityResource(f.entity(entity), f.model, &rejectedFields{})().(*entityResource)
	var resp resource.ConfigureResponse
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: providerData}, &resp)
	return r, resp.Diagnostics
}

func (f *engineFixture) upgrader(entity string) resource.ResourceWithUpgradeState {
	f.t.Helper()
	r, ok := newEntityResource(f.entity(entity), f.model, &rejectedFields{})().(resource.ResourceWithUpgradeState)
	if !ok {
		f.t.Fatal("the generic resource has no state upgraders")
	}
	return r
}

func (f *engineFixture) upgraderVersions(entity string) []int64 {
	var out []int64
	for v := range f.upgrader(entity).UpgradeState(context.Background()) {
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}

// upgradeState runs the upgrader for version on a raw JSON state, and returns the attributes of the upgraded state.
func (f *engineFixture) upgradeState(entity string, version int64, rawJSON string) map[string]tftypes.Value {
	f.t.Helper()
	ctx := context.Background()
	r := f.upgrader(entity)
	upgrader, ok := r.UpgradeState(ctx)[version]
	if !ok {
		f.t.Fatalf("no state upgrader for version %d", version)
	}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	req := resource.UpgradeStateRequest{RawState: &tfprotov6.RawState{JSON: []byte(rawJSON)}}
	resp := resource.UpgradeStateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	upgrader.StateUpgrader(ctx, req, &resp)
	if resp.Diagnostics.HasError() {
		f.t.Fatalf("upgrade failed: %v", resp.Diagnostics)
	}
	var attrs map[string]tftypes.Value
	if err := resp.State.Raw.As(&attrs); err != nil {
		f.t.Fatal(err)
	}
	return attrs
}

// legacyApplicationProvider serves balena_application at schema version 0, with organization as a string. It
// writes the old state that the upgrade test starts from.
type legacyApplicationProvider struct {
	id int64
}

func legacyApplicationFactories(id int64) map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"balena": providerserver.NewProtocol6WithError(legacyApplicationProvider{id: id}),
	}
}

func (p legacyApplicationProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "balena"
}

func (p legacyApplicationProvider) Schema(context.Context, provider.SchemaRequest, *provider.SchemaResponse) {
}

func (p legacyApplicationProvider) Configure(context.Context, provider.ConfigureRequest, *provider.ConfigureResponse) {
}

func (p legacyApplicationProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{func() resource.Resource { return legacyApplication(p) }}
}

func (p legacyApplicationProvider) DataSources(context.Context) []func() datasource.DataSource {
	return nil
}

type legacyApplication struct {
	id int64
}

func (r legacyApplication) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_application"
}

func (r legacyApplication) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = rschema.Schema{
		Attributes: map[string]rschema.Attribute{
			"id":           rschema.Int64Attribute{Computed: true},
			"app_name":     rschema.StringAttribute{Required: true},
			"organization": rschema.StringAttribute{Required: true},
		},
	}
}

func (r legacyApplication) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	resp.State.Raw = req.Plan.Raw
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), r.id)...)
}

func (r legacyApplication) Read(context.Context, resource.ReadRequest, *resource.ReadResponse) {}

func (r legacyApplication) Update(_ context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.State.Raw = req.Plan.Raw
}

func (r legacyApplication) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}
