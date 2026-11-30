//go:build !integration

package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
	"github.com/alchemaxinc/terraform-provider-balena/internal/pine"
)

func TestSlowProbeDoesNotBlockOtherEntities(t *testing.T) {
	m, err := model.Load()
	if err != nil {
		t.Fatal(err)
	}
	entity := func(name string) model.Entity {
		for _, e := range m.Entities {
			if e.TerraformName == name {
				return e
			}
		}
		t.Fatalf("no entity %s", name)
		return model.Entity{}
	}

	release := make(chan struct{})
	probing := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/application") {
			select {
			case probing <- struct{}{}:
			default:
			}
			<-release
		}
		_, _ = w.Write([]byte(`{"d":[]}`))
	}))
	defer srv.Close()
	var wg sync.WaitGroup
	// The handler waits on release, so it must close before srv.Close, also when the test fails.
	defer wg.Wait()
	defer close(release)
	c := pine.New(srv.URL, m.Source.APIVersion, "token", "test", pine.WithMaxRetries(0))
	rejected := &rejectedFields{}

	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _, _ = rejected.selectFor(context.Background(), c, entity("application"))
	}()
	<-probing

	done := make(chan error, 1)
	go func() {
		_ = rejected.selected(entity("application"))
		_, _, err := rejected.selectFor(context.Background(), c, entity("device_type"))
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the probe of application blocked the probe of device_type")
	}
}
