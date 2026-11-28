//go:build !integration

package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
)

func TestProviderRegistersEveryEntity(t *testing.T) {
	m, err := model.Load()
	if err != nil {
		t.Fatal(err)
	}
	wantResources := map[string]bool{}
	wantDataSources := map[string]bool{}
	for _, e := range m.Entities {
		wantDataSources["balena_"+e.TerraformName] = true
		if e.IsResource() {
			wantResources["balena_"+e.TerraformName] = true
		}
	}

	server, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}

	if len(resp.ResourceSchemas) != len(wantResources) {
		t.Errorf("resources = %d, want %d", len(resp.ResourceSchemas), len(wantResources))
	}
	for name := range wantResources {
		if _, ok := resp.ResourceSchemas[name]; !ok {
			t.Errorf("resource %s is not registered", name)
		}
	}
	if len(resp.DataSourceSchemas) != len(wantDataSources) {
		t.Errorf("data sources = %d, want %d", len(resp.DataSourceSchemas), len(wantDataSources))
	}
	for name := range wantDataSources {
		if _, ok := resp.DataSourceSchemas[name]; !ok {
			t.Errorf("data source %s is not registered", name)
		}
	}
}

func TestProviderSchemaValid(t *testing.T) {
	server, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Errorf("%s: %s", d.Summary, d.Detail)
		}
	}
	if resp.Provider == nil {
		t.Fatal("no provider schema")
	}
}
