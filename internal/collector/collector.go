package collector

import (
	"context"
	"sort"

	"aisuan/internal/contract"
)

// Collector is the uniform interface every hardware module collector implements.
type Collector interface {
	Name() string
	RequiredTools() []string
	Collect(ctx context.Context, mode contract.Mode) (*contract.Module, error)
}

// All returns the nine collectors in a fixed, documented order.
func All() []Collector {
	return []Collector{
		&CPU{},
		&Memory{},
		&Disk{},
		&Network{},
		&GPU{},
		&BMC{},
		&RAID{},
		&Motherboard{},
		&PSU{},
	}
}

// ByName returns the collector with the given name, if any.
func ByName(name string) (Collector, bool) {
	for _, c := range All() {
		if c.Name() == name {
			return c, true
		}
	}
	return nil, false
}

// RequiredTools returns the deduplicated union of every collector's required tools.
func RequiredTools() []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range All() {
		for _, t := range c.RequiredTools() {
			if !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	sort.Strings(out)
	return out
}
