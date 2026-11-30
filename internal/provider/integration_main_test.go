//go:build integration

package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
	"github.com/alchemaxinc/terraform-provider-balena/internal/pine"
)

const (
	// TEST_DEVICE_TYPE is the device type of the test applications. Device registration accepts it.
	TEST_DEVICE_TYPE = "raspberrypi4-64"
	// WHOAMI_TIMEOUT bounds the check that the key authenticates.
	WHOAMI_TIMEOUT = 2 * time.Minute
	// ORG_CREATE_ATTEMPTS is the maximum number of attempts to create the test organization. Balena applies a rate
	// limit to this request.
	ORG_CREATE_ATTEMPTS = 5
	// ORG_CREATE_BACKOFF, multiplied by the attempt number, is the time to wait after a 429. It is longer than the
	// backoff of the client, which also retries a 429.
	ORG_CREATE_BACKOFF = 30 * time.Second
)

var (
	// testLog writes the setup and cleanup messages of the live tests. It is not the standard logger, because
	// terraform-plugin-testing sets the output of the standard logger from TF_LOG. When TF_LOG is not set,
	// terraform-plugin-testing discards that output.
	testLog = log.New(os.Stderr, "", log.LstdFlags)
	// testAccClient is a Pine client with the key of the run. It is nil when BALENA_API_TOKEN is not set.
	testAccClient *pine.Client
	// testAccUserID is the id of the user that owns the key. A device registration names it.
	testAccUserID int64

	testAccOrgOnce sync.Once
	testAccOrg     testOrganization
	testAccOrgErr  error
)

// testAccProtoV6ProviderFactories starts a new provider for each Terraform command, as Terraform does.
var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"balena": func() (tfprotov6.ProviderServer, error) {
		return providerserver.NewProtocol6WithError(New("test")())()
	},
}

// testOrganization is the organization that holds the rows of the live tests.
type testOrganization struct {
	id      int64
	handle  string
	created bool
}

// TestMain checks that the key authenticates before a live test runs. At the end, it tries to delete the test
// organization, if the run created one.
func TestMain(m *testing.M) {
	os.Exit(runIntegrationTests(m))
}

// runIntegrationTests holds the deferred cleanup, because os.Exit does not run deferred calls.
func runIntegrationTests(m *testing.M) int {
	token := os.Getenv("BALENA_API_TOKEN")
	if token == "" {
		testLog.Println("BALENA_API_TOKEN is not set, so the live tests skip")
		return m.Run()
	}

	mdl, err := model.Load()
	if err != nil {
		testLog.Printf("cannot load the model: %v", err)
		return 1
	}
	client := pine.New(os.Getenv("BALENA_API_URL"), mdl.Source.APIVersion, token, "terraform-provider-balena/test")
	ctx, cancel := context.WithTimeout(context.Background(), WHOAMI_TIMEOUT)
	defer cancel()
	userID, err := whoami(ctx, client)
	if err != nil {
		testLog.Printf("BALENA_API_TOKEN does not authenticate as a user: %v", err)
		return 1
	}
	testAccClient, testAccUserID = client, userID

	defer deleteTestOrganization()
	return m.Run()
}

// whoami returns the user id of the key, as auth.getUserInfo of balena-sdk does. A bad key fails here. Otherwise, the
// 401 responses of a bad key look like sets that the key cannot see.
func whoami(ctx context.Context, c *pine.Client) (int64, error) {
	data, err := c.Do(ctx, http.MethodGet, "/actor/v1/whoami", nil, nil)
	if err != nil {
		return 0, err
	}
	var actor struct {
		ActorType   string `json:"actorType"`
		ActorTypeID int64  `json:"actorTypeId"`
	}
	if err := json.Unmarshal(data, &actor); err != nil {
		return 0, fmt.Errorf("decode the whoami response: %w", err)
	}
	if actor.ActorType != "user" || actor.ActorTypeID == 0 {
		return 0, fmt.Errorf("the key belongs to a %q actor, not to a user", actor.ActorType)
	}
	return actor.ActorTypeID, nil
}

// testAccPreCheck skips a test that runs Terraform against the live API, unless TF_ACC and BALENA_API_TOKEN are set.
func testAccPreCheck(t *testing.T) {
	t.Helper()
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("%s must be set for acceptance tests", resource.EnvTfAcc)
	}
	requireAPI(t)
}

// requireAPI skips a test that calls the live API, unless BALENA_API_TOKEN is set.
func requireAPI(t *testing.T) {
	t.Helper()
	if testAccClient == nil {
		t.Skip("BALENA_API_TOKEN must be set for live tests")
	}
}

// testAccOrganization returns the test organization. The first call creates it, unless BALENA_TEST_ORG_ID names an
// organization to use. Tests that do not need it, such as TestConformance, do not create it.
func testAccOrganization(t *testing.T) testOrganization {
	t.Helper()
	testAccOrgOnce.Do(func() {
		testAccOrg, testAccOrgErr = setUpTestOrganization(context.Background(), testAccClient)
	})
	if testAccOrgErr != nil {
		t.Fatalf("no test organization: %v", testAccOrgErr)
	}
	return testAccOrg
}

func setUpTestOrganization(ctx context.Context, c *pine.Client) (testOrganization, error) {
	if raw := os.Getenv("BALENA_TEST_ORG_ID"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return testOrganization{}, fmt.Errorf("BALENA_TEST_ORG_ID %q is not a number", raw)
		}
		row, err := c.Get(ctx, "organization", id, []string{"handle"})
		if err != nil {
			return testOrganization{}, fmt.Errorf("read the organization BALENA_TEST_ORG_ID: %w", err)
		}
		handle, _ := row["handle"].(string)
		testLog.Printf("using the test organization %d (%s)", id, handle)
		return testOrganization{id: id, handle: handle}, nil
	}

	handle := "tf_acc_" + strconv.Itoa(acctest.RandInt())
	body := map[string]any{"name": "TF Acc Test " + handle, "handle": handle}
	for attempt := 1; ; attempt++ {
		row, err := c.Create(ctx, "organization", body)
		if err == nil {
			id, ok := row["id"].(float64)
			if !ok {
				return testOrganization{}, fmt.Errorf("the organization %s was created, but the response has no id", handle)
			}
			testLog.Printf("created the test organization %d (%s)", int64(id), handle)
			return testOrganization{id: int64(id), handle: handle, created: true}, nil
		}
		var perr *pine.Error
		if attempt == ORG_CREATE_ATTEMPTS || !errors.As(err, &perr) || perr.StatusCode != http.StatusTooManyRequests {
			return testOrganization{}, fmt.Errorf("create the test organization: %w", err)
		}
		wait := time.Duration(attempt) * ORG_CREATE_BACKOFF
		testLog.Printf("organization create is rate limited, waiting %s before attempt %d", wait, attempt+1)
		time.Sleep(wait)
	}
}

// deleteTestOrganization tries to delete the test organization, if this run created it. Then it reads the
// organization again to check that it is gone. It only logs an error, because the tests are complete.
func deleteTestOrganization() {
	if !testAccOrg.created {
		return
	}
	ctx := context.Background()
	err := testAccClient.Delete(ctx, "organization", testAccOrg.id)
	if err == nil {
		_, err = testAccClient.Get(ctx, "organization", testAccOrg.id, []string{ATTR_ID})
		if pine.IsNotFound(err) {
			testLog.Printf("deleted the test organization %d", testAccOrg.id)
			return
		}
		if err == nil {
			err = errors.New("the API accepted the DELETE, but the organization still exists")
		}
	}
	testLog.Printf("could not delete the test organization %d (%s), delete it by hand: %v",
		testAccOrg.id, testAccOrg.handle, err)
}
