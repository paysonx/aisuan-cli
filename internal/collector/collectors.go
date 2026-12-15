package collector

import (
	"context"
	"fmt"

	"aisuan/internal/contract"
)

// Stubs for the eight collectors. Each is replaced by its full implementation in
// its own task (T3–T10), at which point its definition moves out of this file.

type Motherboard struct{}

func (Motherboard) Name() string            { return "motherboard" }
func (Motherboard) RequiredTools() []string { return []string{"dmidecode"} }
func (Motherboard) Collect(context.Context, contract.Mode) (*contract.Module, error) {
	return nil, fmt.Errorf("motherboard collector not implemented")
}
