package config

import (
	"context"
	"slices"

	"github.com/lakkiy/oi/internal/provider"
)

// KnownModels provides an offline list, including manually configured aliases.
func (c Config) KnownModels() []string {
	var names []string
	add := func(name string) {
		spec, err := provider.ParseModel(name)
		if _, ok := c.Providers[spec.Provider]; err == nil && ok {
			names = append(names, spec.Provider+"/"+spec.Model)
		}
	}
	add(c.Model)
	for name := range c.Prices {
		add(name)
	}
	for name := range c.ContextWindows {
		add(name)
	}
	for name, p := range c.Providers {
		for _, id := range p.Models {
			add(name + "/" + id)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// Use each connection's own base URL and credentials for discovery.
func (c Config) Discover(ctx context.Context, model string) ([]string, error) {
	spec, cfg, err := c.Resolve(model)
	if err != nil {
		return nil, err
	}
	ids, err := provider.ListModels(ctx, cfg)
	if err != nil {
		return nil, err
	}
	for i, id := range ids {
		ids[i] = spec.Provider + "/" + id
	}
	return ids, nil
}

// DiscoverAll refreshes configured catalogs concurrently without passing a
// conversation or a project path to the endpoints.
func (c Config) DiscoverAll(ctx context.Context) ([]string, error) {
	type result struct {
		names []string
		err   error
	}
	results := make(chan result, len(c.Providers))
	count := 0
	for name := range c.Providers {
		if _, _, err := c.Resolve(name + "/catalog"); err != nil {
			continue
		}
		count++
		go func() {
			names, err := c.Discover(ctx, name+"/catalog")
			results <- result{names, err}
		}()
	}
	var names []string
	var failed error
	for range count {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case r := <-results:
			if r.err != nil {
				failed = r.err
			}
			names = append(names, r.names...)
		}
	}
	slices.Sort(names)
	return names, failed
}
