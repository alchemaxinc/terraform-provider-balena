//go:build integration

package provider

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/alchemaxinc/terraform-provider-balena/internal/pine"
)

const (
	// PROVISIONING_KEY_LIFETIME is how long the provisioning key of a test device registration stays valid.
	PROVISIONING_KEY_LIFETIME = 24 * time.Hour
)

// registeredDevice is a device record that registerDevice created.
type registeredDevice struct {
	id   int64
	uuid string
}

// deviceConfig returns a configuration that adopts the device with the uuid, through a data source and an import
// block. The resource block gets the extra attributes.
func deviceConfig(uuid, attributes string) string {
	return fmt.Sprintf(`
data "balena_device" "test" {
  filter = {
    uuid = %q
  }
}

import {
  to = balena_device.test
  id = data.balena_device.test.id
}

resource "balena_device" "test" {
%s}
`, uuid, attributes)
}

func TestAccDeviceLifecycle(t *testing.T) {
	testAccPreCheck(t)
	org := testAccOrganization(t)
	app := createTestApplication(t, org.id)
	device := registerDevice(t, app)
	name := acctest.RandomWithPrefix("tf-acc")
	const address = "balena_device.test"
	managed := fmt.Sprintf(`
  device_name = %q
  note        = "managed by the acceptance tests"
`, name)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkDeviceRetained(device.id),
		Steps: []resource.TestStep{
			{
				Config: deviceConfig(device.uuid, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", strconv.FormatInt(device.id, 10)),
					resource.TestCheckResourceAttr(address, "uuid", device.uuid),
					resource.TestCheckResourceAttr(address, "belongs_to__application", strconv.FormatInt(app, 10)),
				),
			},
			{
				Config: deviceConfig(device.uuid, managed),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "device_name", name),
					resource.TestCheckResourceAttr(address, "note", "managed by the acceptance tests"),
				),
			},
			{
				Config:      deviceConfig(device.uuid, managed+"  os_version = \"balenaOS 6.0.0\"\n"),
				ExpectError: regexp.MustCompile(`(?s)Invalid Configuration for Read-Only Attribute.*os_version`),
			},
			// The destroy at the end of the test validates the configuration of the last step, so the last step
			// must be valid.
			{
				Config: deviceConfig(device.uuid, managed),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

// checkDeviceRetained is a CheckDestroy that fails unless the device is still in Balena, because destroy must only
// remove it from the state.
func checkDeviceRetained(id int64) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if _, err := testAccClient.Get(context.Background(), "device", id, []string{ATTR_ID}); err != nil {
			return fmt.Errorf("device %d is not in Balena after destroy: %w", id, err)
		}
		return nil
	}
}

// createTestApplication creates an application with the device type TEST_DEVICE_TYPE in the organization, through the
// API. Cleanup deletes it.
func createTestApplication(t *testing.T, org int64) int64 {
	t.Helper()
	ctx := t.Context()
	deviceTypes, err := testAccClient.List(ctx, "device_type", pine.Query{
		Filter: pine.Eq("slug", TEST_DEVICE_TYPE),
		Select: []string{ATTR_ID},
		Top:    2,
	})
	if err != nil {
		t.Fatalf("find the device type %s: %v", TEST_DEVICE_TYPE, err)
	}
	if len(deviceTypes) != 1 {
		t.Fatalf("%d device types have the slug %s, want 1", len(deviceTypes), TEST_DEVICE_TYPE)
	}
	row, err := testAccClient.Create(ctx, "application", map[string]any{
		"app_name":            acctest.RandomWithPrefix("tf-acc"),
		"organization":        org,
		"is_for__device_type": deviceTypes[0][ATTR_ID],
	})
	if err != nil {
		t.Fatalf("create an application: %v", err)
	}
	id, ok := row[ATTR_ID].(float64)
	if !ok {
		t.Fatal("the application was created, but the response has no id")
	}
	t.Cleanup(func() { deleteRow(t, "application", int64(id)) })
	return int64(id)
}

// registerDevice registers a device record in the application, as device.register of balena-sdk does. It uses a
// provisioning key of the application, and no hardware. Cleanup deletes the record.
func registerDevice(t *testing.T, app int64) registeredDevice {
	t.Helper()
	uuid := newDeviceUUID(t)
	data, err := testAccClient.Do(t.Context(), http.MethodPost, "/device/register", map[string]any{
		"user":        testAccUserID,
		"application": app,
		"uuid":        uuid,
		"device_type": TEST_DEVICE_TYPE,
	}, http.Header{"Authorization": {"Bearer " + provisioningKey(t, app)}})
	if err != nil {
		t.Fatalf("register a device: %v", err)
	}
	// The response also holds the API key of the device, so the test logs neither the body nor the decode error.
	var device struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(data, &device); err != nil || device.ID == 0 {
		t.Fatal("the registration response has no device id")
	}
	t.Cleanup(func() { deleteRow(t, "device", device.ID) })
	return registeredDevice{id: device.ID, uuid: uuid}
}

// provisioningKey creates a provisioning key of the application, as application.generateProvisioningKey of
// balena-sdk does. The key is a secret, so the test logs neither the body nor the decode error.
func provisioningKey(t *testing.T, app int64) string {
	t.Helper()
	data, err := testAccClient.Do(t.Context(), http.MethodPost, "/api-key/v2/", map[string]any{
		"actorType":   "application",
		"actorTypeId": app,
		"roles":       []string{"provisioning-api-key"},
		"name":        "tf-acc",
		"description": "tf-acc",
		"expiryDate":  time.Now().Add(PROVISIONING_KEY_LIFETIME).UTC().Format(time.RFC3339),
	}, nil)
	if err != nil {
		t.Fatalf("create a provisioning key: %v", err)
	}
	var key string
	if err := json.Unmarshal(data, &key); err != nil || key == "" {
		t.Fatal("the provisioning key response is not a JSON string")
	}
	return key
}

// newDeviceUUID returns 32 random lowercase hex digits, the uuid format of balena-register-device.
func newDeviceUUID(t *testing.T) string {
	t.Helper()
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// deleteRow deletes a row that a test created through the API. It runs in cleanup, after the testing package cancels
// the context of the test, so it does not use that context.
func deleteRow(t *testing.T, entity string, id int64) {
	t.Helper()
	if err := testAccClient.Delete(context.Background(), entity, id); err != nil && !pine.IsNotFound(err) {
		t.Errorf("delete row %d of %s: %v", id, entity, err)
	}
}
