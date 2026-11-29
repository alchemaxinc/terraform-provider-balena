//go:build !integration

package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/alchemaxinc/terraform-provider-balena/internal/pine"
)

func (f *engineFixture) applicationConfig(attributes string) string {
	return fmt.Sprintf(`
resource "balena_application" "test" {
  app_name            = "fleet"
  organization        = %d
  is_for__device_type = %d
%s
}
`, f.org, f.deviceType, attributes)
}

func (f *engineFixture) releaseConfig(application int64, attributes string) string {
	return fmt.Sprintf(`
resource "balena_release" "test" {
  belongs_to__application = %d
  commit                  = "abc123"
%s
}
`, application, attributes)
}

func (f *engineFixture) deviceImportConfig(id int64, attributes string) string {
	return fmt.Sprintf(`
import {
  to = balena_device.test
  id = "%d"
}

resource "balena_device" "test" {
%s
}
`, id, attributes)
}

func (f *engineFixture) checkRows(entity string, want int) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if got := len(f.srv.Rows(entity)); got != want {
			return fmt.Errorf("%s has %d rows, want %d", entity, got, want)
		}
		return nil
	}
}

// checkBodies compares the bodies of every request with method on entity, in order.
func (f *engineFixture) checkBodies(method, entity string, want []map[string]any) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if got := f.bodies(method, entity); !reflect.DeepEqual(got, want) {
			return fmt.Errorf("%s bodies on %s = %v, want %v", method, entity, got, want)
		}
		return nil
	}
}

func (f *engineFixture) bodies(method, entity string) []map[string]any {
	collection := "/" + f.model.Source.APIVersion + "/" + entity
	var out []map[string]any
	for _, r := range f.srv.Requests() {
		if r.Method == method && (r.Path == collection || strings.HasPrefix(r.Path, collection+"(")) {
			out = append(out, r.Body)
		}
	}
	return out
}

func TestResourceCreateReadDelete(t *testing.T) {
	f := newEngineFixture(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{{
			Config: f.applicationConfig(""),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("balena_application.test", "id", "1"),
				resource.TestCheckResourceAttr("balena_application.test", "app_name", "fleet"),
				f.checkBodies(http.MethodPost, "application", []map[string]any{{
					"app_name":            "fleet",
					"organization":        float64(f.org),
					"is_for__device_type": float64(f.deviceType),
				}}),
				f.checkRows("application", 1),
			),
		}},
		CheckDestroy: f.checkRows("application", 0),
	})
}

func TestResourceCreateFixUp(t *testing.T) {
	f := newEngineFixture(t)
	f.srv.OnCreate("application", func(row map[string]any) {
		row["should_track_latest_release"] = true
	})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{{
			Config: f.applicationConfig(`  should_track_latest_release = false`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("balena_application.test", "should_track_latest_release", "false"),
				f.checkBodies(http.MethodPatch, "application", []map[string]any{{"should_track_latest_release": false}}),
			),
		}},
	})
}

func TestResourceCreateFailureTaints(t *testing.T) {
	f := newEngineFixture(t)
	f.srv.OnCreate("application", func(row map[string]any) {
		row["should_track_latest_release"] = true
	})
	f.srv.FailNext(http.MethodPatch, "application", http.StatusBadRequest, 1)
	config := f.applicationConfig(`  should_track_latest_release = false`)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`HTTP\s+400`),
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("balena_application.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("balena_application.test", "id", "2"),
					f.checkRows("application", 1),
				),
			},
		},
		CheckDestroy: f.checkRows("application", 0),
	})
}

func TestResourceCreateReadsBackAllFields(t *testing.T) {
	f := newEngineFixture(t)
	app := f.seedApplication()
	f.srv.HideFromDefault("release", "raw_version")
	f.srv.OnCreate("release", func(row map[string]any) {
		row["raw_version"] = "1.0.0"
	})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{{
			Config: f.releaseConfig(app, ""),
			Check:  resource.TestCheckResourceAttr("balena_release.test", "raw_version", "1.0.0"),
		}},
	})
}

func TestResourceJSONNullRefused(t *testing.T) {
	f := newEngineFixture(t)
	app := f.seedApplication()

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{
			{
				Config:      f.releaseConfig(app, `  contract = jsonencode(null)`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)JSON\s+literal\s+null.*add\s+"contract"\s+to\s+null_fields`),
			},
			{
				Config:      f.releaseConfig(app, `  composition = jsonencode(null)`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)JSON\s+literal\s+null.*does\s+not\s+accept\s+null`),
			},
			{
				Config: f.releaseConfig(app, `  contract = jsonencode({ type = "sw.application" })`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("balena_release.test", "contract", `{"type":"sw.application"}`),
					f.checkBodies(http.MethodPost, "release", []map[string]any{{
						"belongs_to__application": float64(app),
						"commit":                  "abc123",
						"contract":                map[string]any{"type": "sw.application"},
					}}),
				),
			},
		},
	})
}

func TestResourceReadFallback(t *testing.T) {
	f := newEngineFixture(t)
	f.srv.RejectSelect("application", "is_discoverable")
	f.srv.OnCreate("application", func(row map[string]any) {
		row["is_discoverable"] = true
	})
	config := f.applicationConfig("")
	isNull := resource.TestCheckNoResourceAttr("balena_application.test", "is_discoverable")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{
			{Config: config, Check: isNull},
			{Config: config, PlanOnly: true},
			{RefreshState: true, Check: isNull},
		},
	})

	if !f.warned("is_discoverable") {
		t.Errorf("no warning names is_discoverable, warnings: %q", f.log.warnings())
	}
}

func TestResourceReadFallbackProbesOnce(t *testing.T) {
	f := newEngineFixture(t)
	id := f.seedApplication()
	f.srv.RejectSelect("application", "is_discoverable")
	ctx := context.Background()
	c := f.client()
	e := f.entity("application")
	rejected := &rejectedFields{}

	read := func() []string {
		t.Helper()
		var row map[string]any
		found, err := rejected.withReadFallback(ctx, c, e, func(selectFields []string) error {
			var err error
			row, err = c.Get(ctx, "application", id, selectFields)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if row["app_name"] != "fleet" {
			t.Errorf("app_name = %v, want fleet", row["app_name"])
		}
		if _, ok := row["is_discoverable"]; ok {
			t.Error("the row has the rejected field is_discoverable")
		}
		return found
	}

	if got := read(); !reflect.DeepEqual(got, []string{"is_discoverable"}) {
		t.Errorf("first read found %v, want [is_discoverable]", got)
	}
	sent := len(f.srv.Requests())
	if got := read(); len(got) != 0 {
		t.Errorf("second read found %v again", got)
	}
	if n := len(f.srv.Requests()) - sent; n != 1 {
		t.Errorf("second read sent %d requests, want 1", n)
	}
}

func TestResourceReadFallbackEntityNotVisible(t *testing.T) {
	f := newEngineFixture(t)
	id := f.seedApplication()
	f.srv.RejectSelect("application", "id")
	ctx := context.Background()
	c := f.client()

	_, err := (&rejectedFields{}).withReadFallback(ctx, c, f.entity("application"), func(selectFields []string) error {
		_, err := c.Get(ctx, "application", id, selectFields)
		return err
	})

	var perr *pine.Error
	if !errors.As(err, &perr) || perr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("err = %v, want a 401", err)
	}
	if want := fmt.Sprintf("/%s/application(%d)", f.model.Source.APIVersion, id); perr.Path != want {
		t.Errorf("err is for %s, want the first read of %s", perr.Path, want)
	}
}

func TestResourceNullFields(t *testing.T) {
	f := newEngineFixture(t)
	app := f.seedApplication()
	patched := 0
	f.srv.OnPatch("release", func(row map[string]any) {
		patched++
		row["update_timestamp"] = fmt.Sprintf("2026-11-28T10:00:%02dZ", patched)
	})
	nullNote := map[string]any{"note": nil}
	nulled := f.releaseConfig(app, `  null_fields = ["note"]`)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{
			{
				Config: f.releaseConfig(app, `  note = "hello"`),
				Check:  resource.TestCheckResourceAttr("balena_release.test", "note", "hello"),
			},
			{
				Config: nulled,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("balena_release.test", "note"),
					f.checkBodies(http.MethodPatch, "release", []map[string]any{nullNote}),
				),
			},
			{
				PreConfig: func() {
					f.patchExternally("release", f.onlyRowID("release"), map[string]any{"note": "external"})
				},
				Config: nulled,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("balena_release.test", "note"),
					resource.TestCheckResourceAttr("balena_release.test", "update_timestamp", "2026-11-28T10:00:03Z"),
					f.checkBodies(http.MethodPatch, "release", []map[string]any{nullNote, {"note": "external"}, nullNote}),
				),
			},
		},
	})
}

func TestResourceNullFieldsValidation(t *testing.T) {
	f := newEngineFixture(t)
	cases := []struct {
		attributes string
		want       string
	}{
		{`  null_fields = ["bogus"]`, `(?s)null_fields names an unknown field.*"bogus"`},
		{`  null_fields = ["is_discoverable"]`, `(?s)null_fields names a read-only field.*"is_discoverable"`},
		{`  null_fields = ["slug"]`, `(?s)null_fields names a field that cannot be null.*"slug"`},
		{
			"  is_stored_at__repository_url = \"https://example.com\"\n  null_fields = [\"is_stored_at__repository_url\"]",
			`(?s)null_fields names a configured field.*"is_stored_at__repository_url"`,
		},
	}
	steps := make([]resource.TestStep, 0, len(cases))
	for _, c := range cases {
		steps = append(steps, resource.TestStep{
			Config:      f.applicationConfig(c.attributes),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(c.want),
		})
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps:                    steps,
	})
}

func TestResourceUpdateReportsDifferingField(t *testing.T) {
	f := newEngineFixture(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{
			{Config: f.applicationConfig(`  should_track_latest_release = true`)},
			{
				PreConfig: func() {
					f.srv.OnPatch("application", func(row map[string]any) {
						row["should_track_latest_release"] = true
					})
				},
				Config:      f.applicationConfig(`  should_track_latest_release = false`),
				ExpectError: regexp.MustCompile(`(?s)did not keep.*should_track_latest_release`),
			},
		},
	})
}

func TestResourceUnconfiguredFieldsDoNotDrift(t *testing.T) {
	f := newEngineFixture(t)
	config := f.applicationConfig("")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					f.patchExternally("application", f.onlyRowID("application"), map[string]any{"is_public": true})
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("balena_application.test", "is_public", "true"),
					f.checkBodies(http.MethodPatch, "application", []map[string]any{{"is_public": true}}),
				),
			},
		},
	})
}

func TestResourceUnknownReference(t *testing.T) {
	f := newEngineFixture(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
resource "balena_organization" "new" {
  name   = "New"
  handle = "new"
}

resource "balena_application" "test" {
  app_name            = "fleet"
  organization        = balena_organization.new.id
  is_for__device_type = %d
}
`, f.deviceType),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectUnknownValue("balena_application.test", tfjsonpath.New("organization")),
				},
			},
			Check: resource.TestCheckResourceAttrPair(
				"balena_application.test", "organization", "balena_organization.new", "id",
			),
		}},
	})
}

func TestResourceReadRemovesMissingRow(t *testing.T) {
	f := newEngineFixture(t)
	config := f.applicationConfig("")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() { f.deleteExternally("application", f.onlyRowID("application")) },
				Config:    config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("balena_application.test", plancheck.ResourceActionCreate),
					},
				},
			},
		},
	})
}

func TestResourceDeleteAcceptsNotFound(t *testing.T) {
	f := newEngineFixture(t)
	config := f.applicationConfig("")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() { f.srv.FailNext(http.MethodDelete, "application", http.StatusNotFound, 1) },
				Config:    config,
				Destroy:   true,
				Check:     f.checkBodies(http.MethodDelete, "application", []map[string]any{nil}),
			},
		},
	})
}

func TestResourceCreateRefusalSuggestsImport(t *testing.T) {
	f := newEngineFixture(t)
	config := f.applicationConfig("")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { f.srv.FailNext(http.MethodPost, "application", http.StatusForbidden, 1) },
				Config:      config,
				ExpectError: regexp.MustCompile(`(?s)can\s+only\s+be\s+imported.*to = balena_application\.example`),
			},
			{
				PreConfig:   func() { f.srv.FailNext(http.MethodPost, "application", http.StatusInternalServerError, 1) },
				Config:      config,
				ExpectError: regexp.MustCompile(`(?s)HTTP\s+500.*to = balena_application\.example`),
			},
		},
	})
}

func TestResourceImportEmptyPlan(t *testing.T) {
	f := newEngineFixture(t)
	id := f.seedApplication()

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
import {
  to = balena_application.test
  id = "%d"
}

resource "balena_application" "test" {
  app_name = "fleet"
}
`, id),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("balena_application.test", "id", strconv.FormatInt(id, 10)),
				resource.TestCheckResourceAttr("balena_application.test", "organization", strconv.FormatInt(f.org, 10)),
			),
		}},
	})
}

func TestResourceImportRejectsNonNumericID(t *testing.T) {
	f := newEngineFixture(t)
	f.seedApplication()

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{{
			Config: `
import {
  to = balena_application.test
  id = "fleet"
}

resource "balena_application" "test" {}
`,
			ExpectError: regexp.MustCompile(`Invalid import ID`),
		}},
	})
}

func TestResourceConfigureChecksProviderData(t *testing.T) {
	f := newEngineFixture(t)

	if r, diags := f.configure("application", nil); diags.HasError() || r.client != nil {
		t.Errorf("nil provider data gave diagnostics %v and client %v, want neither", diags, r.client)
	}
	if _, diags := f.configure("application", "not a client"); !diags.HasError() {
		t.Error("a string as provider data gave no error")
	}
	c := f.client()
	if r, diags := f.configure("application", c); diags.HasError() || r.client != c {
		t.Errorf("a *pine.Client gave diagnostics %v, and the resource did not keep the client", diags)
	}
}

func TestResourceImportOnlyRefusesCreate(t *testing.T) {
	f := newEngineFixture(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{{
			Config: `
resource "balena_api_key" "test" {
  name = "ci"
}
`,
			ExpectError: regexp.MustCompile(`can only be imported`),
		}},
	})

	if got := f.bodies(http.MethodPost, "api_key"); len(got) != 0 {
		t.Errorf("the provider sent POST bodies %v", got)
	}
}

func TestResourceComputedOnlyRefused(t *testing.T) {
	f := newEngineFixture(t)
	id := f.seedDevice()

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{{
			Config:      f.deviceImportConfig(id, `  os_version = "6.0.0"`),
			ExpectError: regexp.MustCompile(`(?s)Invalid Configuration for Read-Only Attribute.*os_version`),
		}},
	})
}

func TestResourceRetainOnDestroy(t *testing.T) {
	f := newEngineFixture(t)
	id := f.seedDevice()

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps: []resource.TestStep{{
			Config: f.deviceImportConfig(id, ""),
			Check:  resource.TestCheckResourceAttr("balena_device.test", "device_name", "kiosk"),
		}},
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			f.checkRows("device", 1),
			f.checkBodies(http.MethodDelete, "device", nil),
		),
	})

	if !f.warned("balena_device") {
		t.Errorf("destroy gave no warning about balena_device, warnings: %q", f.log.warnings())
	}
}

func TestResourceUpgradeKeepsCompatibleValues(t *testing.T) {
	f := newEngineFixture(t)
	id := f.seedApplication()

	upgraded := f.upgradeState("application", 0, fmt.Sprintf(`{"id":%d,"app_name":"fleet","organization":"x"}`, id))
	if want := tftypes.NewValue(tftypes.String, "fleet"); !upgraded["app_name"].Equal(want) {
		t.Errorf("app_name = %v, want %v", upgraded["app_name"], want)
	}
	if want := tftypes.NewValue(tftypes.Number, id); !upgraded["id"].Equal(want) {
		t.Errorf("id = %v, want %v", upgraded["id"], want)
	}
	if !upgraded["organization"].IsNull() {
		t.Errorf("organization = %v, want null", upgraded["organization"])
	}

	resource.UnitTest(t, resource.TestCase{
		Steps: []resource.TestStep{
			{
				ProtoV6ProviderFactories: legacyApplicationFactories(id),
				Config: `
resource "balena_application" "test" {
  app_name     = "fleet"
  organization = "x"
}
`,
			},
			{
				ProtoV6ProviderFactories: f.factories(),
				Config: `
resource "balena_application" "test" {
  app_name = "fleet"
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("balena_application.test", "id", strconv.FormatInt(id, 10)),
					resource.TestCheckResourceAttr("balena_application.test", "organization", strconv.FormatInt(f.org, 10)),
				),
			},
		},
	})
}

func TestResourceUpgradeCoversOlderVersions(t *testing.T) {
	f := newEngineFixture(t)
	f.model.SchemaVersions = map[string]int64{"application": 3}

	if got, want := f.upgraderVersions("application"), []int64{0, 1, 2}; !reflect.DeepEqual(got, want) {
		t.Errorf("upgraders for versions %v, want %v", got, want)
	}
	if got := f.upgraderVersions("organization"); !reflect.DeepEqual(got, []int64{0}) {
		t.Errorf("upgraders for versions %v, want [0]", got)
	}
}
