package provider

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
	"github.com/alchemaxinc/terraform-provider-balena/internal/pine"
)

// rejectedFields keeps, for each entity, the fields that the API rejects in a $select. A provider instance gives
// the same value to all of its resources and data sources, so it probes each entity one time at most in a run. mu
// guards the maps only. A probe holds the lock of its entity, so a slow probe does not block reads of other entities.
type rejectedFields struct {
	mu       sync.Mutex
	byEntity map[string][]string
	probes   map[string]*sync.Mutex
}

func (r *rejectedFields) probeLock(entity string) *sync.Mutex {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.probes == nil {
		r.probes = map[string]*sync.Mutex{}
	}
	if r.probes[entity] == nil {
		r.probes[entity] = &sync.Mutex{}
	}
	return r.probes[entity]
}

func (r *rejectedFields) known(entity string) ([]string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rejected, ok := r.byEntity[entity]
	return rejected, ok
}

// selectFor returns the API names to $select for e without the fields that the API rejects, and the rejected fields
// that this call found. The first call for an entity sends a $select of the first field only, then one request for
// each other field. It does not need a row id, so a list query and a read by id can both use it. Later calls use
// the result of the first call and find no new fields.
func (r *rejectedFields) selectFor(ctx context.Context, c *pine.Client, e model.Entity) ([]string, []string, error) {
	lock := r.probeLock(e.TerraformName)
	lock.Lock()
	defer lock.Unlock()
	if rejected, probed := r.known(e.TerraformName); probed {
		return selectable(e, rejected), nil, nil
	}

	first := e.FirstField().APIName
	if err := probeSelect(ctx, c, e, first); err != nil {
		return nil, nil, err
	}
	rejected := []string{}
	for _, f := range e.Fields {
		if f.APIName == first {
			continue
		}
		err := probeSelect(ctx, c, e, first, f.APIName)
		switch {
		case pine.IsUnauthorized(err):
			rejected = append(rejected, f.APIName)
		case err != nil:
			return nil, nil, err
		}
	}

	r.mu.Lock()
	if r.byEntity == nil {
		r.byEntity = map[string][]string{}
	}
	r.byEntity[e.TerraformName] = rejected
	r.mu.Unlock()
	tflog.Debug(ctx, "probed the fields of an entity", map[string]any{"entity": e.TerraformName, "rejected": rejected})
	return selectable(e, rejected), rejected, nil
}

func (r *rejectedFields) selected(e model.Entity) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return selectable(e, r.byEntity[e.TerraformName])
}

// withReadFallback calls fetch with the fields to $select for e. If the API answers 401, it finds the rejected
// fields with selectFor and calls fetch again without them. It returns the rejected fields that this call found, so
// that the caller gives one warning. If the API also rejects the first field alone, the entity is not visible, so
// withReadFallback returns the error of the first fetch.
func (r *rejectedFields) withReadFallback(ctx context.Context, c *pine.Client, e model.Entity, fetch func(selectFields []string) error) ([]string, error) {
	sel := r.selected(e)
	err := fetch(sel)
	if !pine.IsUnauthorized(err) {
		return nil, err
	}
	reduced, rejected, probeErr := r.selectFor(ctx, c, e)
	switch {
	case pine.IsUnauthorized(probeErr):
		return nil, err
	case probeErr != nil:
		return nil, probeErr
	case len(reduced) == len(sel):
		return nil, err
	}
	return rejected, fetch(reduced)
}

func rejectedWarning(typeName string, e model.Entity, apiNames []string) (string, string) {
	var names []string
	for _, f := range e.Fields {
		if slices.Contains(apiNames, f.APIName) {
			names = append(names, f.TerraformName)
		}
	}
	return "The API rejected fields of " + typeName,
		"The API rejected these fields in $select: " + strings.Join(names, ", ") + ". " +
			"The provider does not read them for the rest of this run, and sets them to null. " +
			"This occurs when the API does not have all the fields of the provider model."
}

func selectable(e model.Entity, rejected []string) []string {
	out := make([]string, 0, len(e.Fields))
	for _, f := range e.Fields {
		if !slices.Contains(rejected, f.APIName) {
			out = append(out, f.APIName)
		}
	}
	return out
}

func probeSelect(ctx context.Context, c *pine.Client, e model.Entity, fields ...string) error {
	_, err := c.List(ctx, e.TerraformName, pine.Query{Select: fields, Top: 1})
	return err
}
