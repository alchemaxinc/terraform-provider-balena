//go:build integration

package provider

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/alchemaxinc/terraform-provider-balena/internal/pine"
)

const (
	// TEST_REPOSITORY_URL is a value for application.is_stored_at__repository_url, which TestAccApplication clears.
	TEST_REPOSITORY_URL = "https://github.com/alchemaxinc/terraform-provider-balena"
)

// applicationConfig returns the configuration of an application in the organization org, with the device type
// TEST_DEVICE_TYPE and the extra attributes.
func applicationConfig(org int64, name, attributes string) string {
	return fmt.Sprintf(`
data "balena_device_type" "test" {
  filter = {
    slug = %q
  }
}

resource "balena_application" "test" {
  app_name            = %q
  organization        = %d
  is_for__device_type = data.balena_device_type.test.id
%s}
`, TEST_DEVICE_TYPE, name, org, attributes)
}

// importSteps imports the resource at address into a fresh state two times. The first import compares every
// attribute with the state of the apply. The second import uses an import block, and the plan after it must be empty.
func importSteps(address string) []resource.TestStep {
	return []resource.TestStep{
		{
			ResourceName:      address,
			ImportState:       true,
			ImportStateVerify: true,
		},
		{
			ResourceName:    address,
			ImportState:     true,
			ImportStateKind: resource.ImportBlockWithID,
			ImportPlanChecks: resource.ImportPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
		},
	}
}

// checkDeleted is a CheckDestroy that fails when a resource of the state still has its row in Balena.
func checkDeleted(s *terraform.State) error {
	for address, rs := range s.RootModule().Resources {
		if strings.HasPrefix(address, "data.") {
			continue
		}
		id, err := strconv.ParseInt(rs.Primary.ID, 10, 64)
		if err != nil {
			return fmt.Errorf("%s has the id %q, which is not a number", address, rs.Primary.ID)
		}
		entity := strings.TrimPrefix(rs.Type, TYPE_NAME_PREFIX)
		_, err = testAccClient.Get(context.Background(), entity, id, []string{ATTR_ID})
		switch {
		case err == nil:
			return fmt.Errorf("%s: row %d of %s still exists after destroy", address, id, entity)
		case !pine.IsNotFound(err):
			return fmt.Errorf("%s: check that row %d of %s is deleted: %w", address, id, entity, err)
		}
	}
	return nil
}

func TestAccApplication(t *testing.T) {
	testAccPreCheck(t)
	org := testAccOrganization(t)
	name := acctest.RandomWithPrefix("tf-acc")
	const address = "balena_application.test"

	steps := []resource.TestStep{{
		Config: applicationConfig(org.id, name, fmt.Sprintf(`
  should_track_latest_release  = false
  is_stored_at__repository_url = %q
`, TEST_REPOSITORY_URL)),
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(address, "app_name", name),
			resource.TestCheckResourceAttr(address, "organization", strconv.FormatInt(org.id, 10)),
			resource.TestCheckResourceAttrPair(address, "is_for__device_type", "data.balena_device_type.test", "id"),
			resource.TestCheckResourceAttr(address, "should_track_latest_release", "false"),
			resource.TestCheckResourceAttr(address, "is_stored_at__repository_url", TEST_REPOSITORY_URL),
		),
	}}
	steps = append(steps, importSteps(address)...)
	steps = append(steps,
		resource.TestStep{
			Config: applicationConfig(org.id, name, `
  should_track_latest_release = false
  null_fields                 = ["is_stored_at__repository_url"]
`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckNoResourceAttr(address, "is_stored_at__repository_url"),
				resource.TestCheckResourceAttr(address, "should_track_latest_release", "false"),
			),
		},
		// An import cannot know the null_fields of the configuration, so the comparison ignores only that attribute.
		resource.TestStep{
			ResourceName:            address,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: []string{ATTR_NULL_FIELDS},
		},
	)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkDeleted,
		Steps:                    steps,
	})
}

func TestAccApplicationEnvironmentVariable(t *testing.T) {
	testAccPreCheck(t)
	org := testAccOrganization(t)
	const address = "balena_application_environment_variable.test"

	steps := []resource.TestStep{{
		Config: applicationConfig(org.id, acctest.RandomWithPrefix("tf-acc"), "") + `
resource "balena_application_environment_variable" "test" {
  application = balena_application.test.id
  name        = "TF_ACC_SECRET"
  value       = "tf-acc-secret-value"
}
`,
		ConfigPlanChecks: resource.ConfigPlanChecks{
			PreApply: []plancheck.PlanCheck{
				plancheck.ExpectSensitiveValue(address, tfjsonpath.New("value")),
			},
		},
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttrPair(address, "application", "balena_application.test", "id"),
			resource.TestCheckResourceAttr(address, "name", "TF_ACC_SECRET"),
			resource.TestCheckResourceAttr(address, "value", "tf-acc-secret-value"),
		),
	}}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkDeleted,
		Steps:                    append(steps, importSteps(address)...),
	})
}

func TestAccApplicationTag(t *testing.T) {
	testAccPreCheck(t)
	org := testAccOrganization(t)
	const address = "balena_application_tag.test"

	steps := []resource.TestStep{{
		Config: applicationConfig(org.id, acctest.RandomWithPrefix("tf-acc"), "") + `
resource "balena_application_tag" "test" {
  application = balena_application.test.id
  tag_key     = "tf-acc"
  value       = "managed by the acceptance tests"
}
`,
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttrPair(address, "application", "balena_application.test", "id"),
			resource.TestCheckResourceAttr(address, "tag_key", "tf-acc"),
			resource.TestCheckResourceAttr(address, "value", "managed by the acceptance tests"),
		),
	}}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkDeleted,
		Steps:                    append(steps, importSteps(address)...),
	})
}

func TestAccApplicationConfigVariable(t *testing.T) {
	testAccPreCheck(t)
	org := testAccOrganization(t)
	const address = "balena_application_config_variable.test"

	steps := []resource.TestStep{{
		Config: applicationConfig(org.id, acctest.RandomWithPrefix("tf-acc"), "") + `
resource "balena_application_config_variable" "test" {
  application = balena_application.test.id
  name        = "BALENA_HOST_CONFIG_gpu_mem"
  value       = "64"
}
`,
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttrPair(address, "application", "balena_application.test", "id"),
			resource.TestCheckResourceAttr(address, "name", "BALENA_HOST_CONFIG_gpu_mem"),
			resource.TestCheckResourceAttr(address, "value", "64"),
		),
	}}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkDeleted,
		Steps:                    append(steps, importSteps(address)...),
	})
}

func TestAccDataSources(t *testing.T) {
	testAccPreCheck(t)
	org := testAccOrganization(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
data "balena_device_type" "test" {
  filter = {
    slug = %q
  }
}

data "balena_organization" "test" {
  filter = {
    handle = %q
  }
}
`, TEST_DEVICE_TYPE, org.handle),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrSet("data.balena_device_type.test", "id"),
				resource.TestCheckResourceAttr("data.balena_device_type.test", "slug", TEST_DEVICE_TYPE),
				resource.TestCheckResourceAttrSet("data.balena_device_type.test", "name"),
				resource.TestCheckResourceAttr("data.balena_organization.test", "id", strconv.FormatInt(org.id, 10)),
				resource.TestCheckResourceAttr("data.balena_organization.test", "handle", org.handle),
			),
		}},
	})
}

func TestAccApiKeyImportOnly(t *testing.T) {
	testAccPreCheck(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
resource "balena_api_key" "test" {
  name = "tf-acc"
}
`,
			// With PlanOnly, a broken guard cannot send a live POST. The pattern matches only the summary of the
			// plan-time refusal, because the apply-time error for a 401 or 403 also says "can only be imported".
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`Error: balena_api_key can only be imported`),
		}},
	})
}
