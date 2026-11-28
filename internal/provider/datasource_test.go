//go:build !integration

package provider

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// queries returns the decoded query of each GET on the collection of entity.
func (f *engineFixture) queries(entity string) []url.Values {
	f.t.Helper()
	collection := "/" + f.model.Source.APIVersion + "/" + entity
	var out []url.Values
	for _, r := range f.srv.Requests() {
		if r.Method == "GET" && r.Path == collection {
			q, err := url.ParseQuery(r.RawQuery)
			if err != nil {
				f.t.Fatal(err)
			}
			out = append(out, q)
		}
	}
	return out
}

func dataSourceTest(f *engineFixture, config string, check resource.TestCheckFunc, expectError *regexp.Regexp) resource.TestCase {
	return resource.TestCase{
		ProtoV6ProviderFactories: f.factories(),
		Steps:                    []resource.TestStep{{Config: config, Check: check, ExpectError: expectError}},
	}
}

func TestDataSourceByID(t *testing.T) {
	f := newEngineFixture(t)

	resource.UnitTest(t, dataSourceTest(f, `
data "balena_device_type" "test" {
  id = `+strconv.FormatInt(f.deviceType, 10)+`
}
`, resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr("data.balena_device_type.test", "slug", "raspberrypi5"),
		resource.TestCheckResourceAttr("data.balena_device_type.test", "name", "Raspberry Pi 5"),
		resource.TestCheckResourceAttr("data.balena_device_type.test", "id", strconv.FormatInt(f.deviceType, 10)),
	), nil))
}

func TestDataSourceByFilter(t *testing.T) {
	f := newEngineFixture(t)
	f.srv.Seed("device_type", map[string]any{"slug": "genericx86", "name": "Generic x86"})

	resource.UnitTest(t, dataSourceTest(f, `
data "balena_device_type" "test" {
  filter = { slug = "raspberrypi5" }
}
`, resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr("data.balena_device_type.test", "id", strconv.FormatInt(f.deviceType, 10)),
		resource.TestCheckResourceAttr("data.balena_device_type.test", "name", "Raspberry Pi 5"),
	), nil))

	for _, q := range f.queries("device_type") {
		if q.Get("$top") != "2" || q.Has("$orderby") {
			t.Errorf("query %v does not have $top=2 without $orderby", q)
		}
	}
}

func TestDataSourceFilterTypes(t *testing.T) {
	f := newEngineFixture(t)
	f.srv.Seed("device_type", map[string]any{"slug": "private", "name": "Private", "is_private": true})

	resource.UnitTest(t, dataSourceTest(f, `
data "balena_device_type" "test" {
  filter = { is_private = "true", slug = "private" }
}
`, resource.TestCheckResourceAttr("data.balena_device_type.test", "name", "Private"), nil))

	var sent bool
	for _, q := range f.queries("device_type") {
		if strings.Contains(q.Get("$filter"), "is_private eq true") {
			sent = true
		}
	}
	if !sent {
		t.Errorf("no query has a boolean filter, queries: %v", f.queries("device_type"))
	}
}

func TestDataSourceFilterQuotes(t *testing.T) {
	f := newEngineFixture(t)
	f.srv.Seed("device_type", map[string]any{"slug": "obrien", "name": "O'Brien"})

	resource.UnitTest(t, dataSourceTest(f, `
data "balena_device_type" "test" {
  filter = { name = "O'Brien" }
}
`, resource.TestCheckResourceAttr("data.balena_device_type.test", "slug", "obrien"), nil))

	var sent bool
	for _, q := range f.queries("device_type") {
		if q.Get("$filter") == "name eq 'O''Brien'" {
			sent = true
		}
	}
	if !sent {
		t.Errorf("no query has the escaped filter, queries: %v", f.queries("device_type"))
	}
}

func TestDataSourceODataFilter(t *testing.T) {
	f := newEngineFixture(t)

	resource.UnitTest(t, dataSourceTest(f, `
data "balena_device_type" "test" {
  odata_filter = "slug eq 'raspberrypi5'"
}
`, resource.TestCheckResourceAttr("data.balena_device_type.test", "name", "Raspberry Pi 5"), nil))
}

func TestDataSourceNoMatch(t *testing.T) {
	f := newEngineFixture(t)

	resource.UnitTest(t, dataSourceTest(f, `
data "balena_device_type" "test" {
  filter = { slug = "missing" }
}
`, nil, regexp.MustCompile(`no device_type matched.*slug eq 'missing'`)))
}

func TestDataSourceTwoMatches(t *testing.T) {
	f := newEngineFixture(t)
	f.srv.Seed("device_type", map[string]any{"slug": "second", "name": "Raspberry Pi 5"})

	resource.UnitTest(t, dataSourceTest(f, `
data "balena_device_type" "test" {
  filter = { name = "Raspberry Pi 5" }
}
`, nil, regexp.MustCompile(`more than one`)))
}

func TestDataSourceSelectorRules(t *testing.T) {
	f := newEngineFixture(t)

	for name, attrs := range map[string]string{
		"none":     ``,
		"two":      `id = 1` + "\n" + `odata_filter = "id eq 1"`,
		"unknown":  `filter = { nope = "x" }`,
		"bad kind": `filter = { is_private = "maybe" }`,
	} {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, dataSourceTest(f, "data \"balena_device_type\" \"test\" {\n"+attrs+"\n}\n", nil,
				regexp.MustCompile(`(?s)(set exactly one|has no field "nope"|not a valid boolean)`)))
		})
	}
}

func TestDataSourceIdless(t *testing.T) {
	f := newEngineFixture(t)
	f.srv.Seed("public_device", map[string]any{"is_of__device_type": f.deviceType, "was_recently_online": true})

	resource.UnitTest(t, dataSourceTest(f, `
data "balena_public_device" "test" {
  filter = { was_recently_online = "true" }
}
`, resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckNoResourceAttr("data.balena_public_device.test", "id"),
		resource.TestCheckResourceAttr("data.balena_public_device.test", "was_recently_online", "true"),
	), nil))

	queries := f.queries("public_device")
	if len(queries) == 0 {
		t.Fatal("the provider sent no query")
	}
	for _, q := range queries {
		if q.Get("$top") != "2" || q.Has("$orderby") {
			t.Errorf("query %v does not have $top=2 without $orderby", q)
		}
	}
}

func TestDataSourceSelect(t *testing.T) {
	f := newEngineFixture(t)

	resource.UnitTest(t, dataSourceTest(f, `
data "balena_device_type" "test" {
  filter = { slug = "raspberrypi5" }
  select = ["id", "slug"]
}
`, resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr("data.balena_device_type.test", "slug", "raspberrypi5"),
		resource.TestCheckNoResourceAttr("data.balena_device_type.test", "name"),
	), nil))

	var sent bool
	for _, q := range f.queries("device_type") {
		if q.Get("$select") == "id,slug" {
			sent = true
		}
	}
	if !sent {
		t.Errorf("no query has $select=id,slug, queries: %v", f.queries("device_type"))
	}
}

func TestDataSourceSelectUnknownField(t *testing.T) {
	f := newEngineFixture(t)

	resource.UnitTest(t, dataSourceTest(f, `
data "balena_device_type" "test" {
  filter = { slug = "raspberrypi5" }
  select = ["nope"]
}
`, nil, regexp.MustCompile(`device_type has no field "nope"`)))
}

func TestDataSourceReadFallback(t *testing.T) {
	f := newEngineFixture(t)
	f.srv.RejectSelect("device_type", "logo")

	resource.UnitTest(t, dataSourceTest(f, `
data "balena_device_type" "test" {
  filter = { slug = "raspberrypi5" }
}
`, resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr("data.balena_device_type.test", "slug", "raspberrypi5"),
		resource.TestCheckNoResourceAttr("data.balena_device_type.test", "logo"),
	), nil))

	if !f.warned("logo") {
		t.Errorf("no warning names logo, warnings: %q", f.log.warnings())
	}
}

func TestDataSourceSelectOnlyRejectedField(t *testing.T) {
	f := newEngineFixture(t)
	f.srv.RejectSelect("device_type", "logo")

	resource.UnitTest(t, dataSourceTest(f, `
data "balena_device_type" "test" {
  filter = { slug = "raspberrypi5" }
  select = ["logo"]
}
`, resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckNoResourceAttr("data.balena_device_type.test", "slug"),
		resource.TestCheckNoResourceAttr("data.balena_device_type.test", "name"),
		resource.TestCheckNoResourceAttr("data.balena_device_type.test", "logo"),
	), nil))

	if !f.warned("logo") {
		t.Errorf("no warning names logo, warnings: %q", f.log.warnings())
	}
}

func TestDataSourceSelectEmpty(t *testing.T) {
	f := newEngineFixture(t)

	resource.UnitTest(t, dataSourceTest(f, `
data "balena_device_type" "test" {
  filter = { slug = "raspberrypi5" }
  select = []
}
`, resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr("data.balena_device_type.test", "id", strconv.FormatInt(f.deviceType, 10)),
		resource.TestCheckNoResourceAttr("data.balena_device_type.test", "slug"),
		resource.TestCheckNoResourceAttr("data.balena_device_type.test", "name"),
	), nil))

	for _, q := range f.queries("device_type") {
		if q.Get("$select") != "id" {
			t.Errorf("query %v does not have $select=id", q)
		}
	}
}
