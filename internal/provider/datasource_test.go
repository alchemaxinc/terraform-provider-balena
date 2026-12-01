//go:build !integration

package provider

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const FILTER_SECRET = "s3cr3t-value"

// queries returns the decoded query of each GET on the collection of entity.
func (f *engineFixture) queries(entity string) []url.Values {
	f.t.Helper()
	collection := "/" + f.model.Source.APIVersion + "/" + entity
	var out []url.Values
	for _, r := range f.srv.Requests() {
		if r.Method == http.MethodGet && r.Path == collection {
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
`, nil, regexp.MustCompile(`no\s+device_type\s+matched\s+the\s+filter\s+on\s+slug`)))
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

func TestDataSourceEmptyFilter(t *testing.T) {
	f := newEngineFixture(t)

	resource.UnitTest(t, dataSourceTest(f, `
data "balena_device_type" "test" {
  filter = {}
}
`, nil, regexp.MustCompile(`filter\s+must\s+name\s+at\s+least\s+one\s+field`)))

	if queries := f.queries("device_type"); len(queries) != 0 {
		t.Errorf("the provider sent queries %v", queries)
	}
}

func TestDataSourceErrorsHideFilterValues(t *testing.T) {
	for name, c := range map[string]struct {
		seed  func(f *engineFixture)
		attrs string
		want  string
	}{
		"no row": {
			attrs: `filter = { slug = "` + FILTER_SECRET + `" }`,
			want:  `no\s+device_type\s+matched\s+the\s+filter\s+on\s+slug`,
		},
		"no row for odata_filter": {
			attrs: `odata_filter = "slug eq '` + FILTER_SECRET + `'"`,
			want:  `no\s+device_type\s+matched\s+the\s+odata_filter`,
		},
		"two rows": {
			seed: func(f *engineFixture) {
				f.srv.Seed("device_type", map[string]any{"slug": "first", "name": FILTER_SECRET})
				f.srv.Seed("device_type", map[string]any{"slug": "second", "name": FILTER_SECRET})
			},
			attrs: `filter = { name = "` + FILTER_SECRET + `" }`,
			want:  `more\s+than\s+one\s+device_type\s+matched\s+the\s+filter\s+on\s+name`,
		},
		"invalid value": {
			attrs: `filter = { is_private = "` + FILTER_SECRET + `" }`,
			want:  `filter\s+value\s+of\s+"is_private"\s+is\s+not\s+a\s+valid\s+boolean`,
		},
		"API error": {
			seed: func(f *engineFixture) {
				f.srv.FailNext(http.MethodGet, "device_type", http.StatusInternalServerError, 5)
			},
			attrs: `filter = { slug = "` + FILTER_SECRET + `" }`,
			want:  `GET\s+/v7/device_type:\s+HTTP\s+500`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newEngineFixture(t)
			if c.seed != nil {
				c.seed(f)
			}

			resource.UnitTest(t, dataSourceTest(f, "data \"balena_device_type\" \"test\" {\n  "+c.attrs+"\n}\n", nil,
				regexp.MustCompile(c.want)))

			errs := f.log.errors()
			if len(errs) == 0 {
				t.Fatal("the provider gave no error diagnostic")
			}
			for _, e := range errs {
				if strings.Contains(e, FILTER_SECRET) {
					t.Errorf("error %q shows the filter value", e)
				}
			}
		})
	}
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

func TestDataSourceSelectKeepsID(t *testing.T) {
	f := newEngineFixture(t)
	id := strconv.FormatInt(f.deviceType, 10)

	resource.UnitTest(t, dataSourceTest(f, `
data "balena_device_type" "filter" {
  filter = { slug = "raspberrypi5" }
  select = ["slug"]
}

data "balena_device_type" "odata" {
  odata_filter = "slug eq 'raspberrypi5'"
  select       = ["name"]
}
`, resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr("data.balena_device_type.filter", "id", id),
		resource.TestCheckResourceAttr("data.balena_device_type.filter", "slug", "raspberrypi5"),
		resource.TestCheckNoResourceAttr("data.balena_device_type.filter", "name"),
		resource.TestCheckResourceAttr("data.balena_device_type.odata", "id", id),
		resource.TestCheckResourceAttr("data.balena_device_type.odata", "name", "Raspberry Pi 5"),
		resource.TestCheckNoResourceAttr("data.balena_device_type.odata", "slug"),
	), nil))

	for _, q := range f.queries("device_type") {
		if !slices.Contains(strings.Split(q.Get("$select"), ","), "id") {
			t.Errorf("query %v does not select id", q)
		}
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
