package collector

import (
	"context"
	"fmt"

	"aisuan/internal/contract"
)

// Stubs for the eight collectors. Each is replaced by its full implementation in
// its own task (T3–T10), at which point its definition moves out of this file.

type CPU struct{}

func (CPU) Name() string            { return "cpu" }
func (CPU) RequiredTools() []string { return []string{"lscpu"} }
func (CPU) Collect(context.Context, contract.Mode) (*contract.Module, error) {
	return nil, fmt.Errorf("cpu collector not implemented")
}

type Memory struct{}

func (Memory) Name() string            { return "memory" }
func (Memory) RequiredTools() []string { return []string{"dmidecode"} }
func (Memory) Collect(context.Context, contract.Mode) (*contract.Module, error) {
	return nil, fmt.Errorf("memory collector not implemented")
}

type Disk struct{}

func (Disk) Name() string            { return "disk" }
func (Disk) RequiredTools() []string { return []string{"lsblk", "smartctl"} }
func (Disk) Collect(context.Context, contract.Mode) (*contract.Module, error) {
	return nil, fmt.Errorf("disk collector not implemented")
}

type Network struct{}

func (Network) Name() string            { return "network" }
func (Network) RequiredTools() []string { return []string{"ip", "ethtool"} }
func (Network) Collect(context.Context, contract.Mode) (*contract.Module, error) {
	return nil, fmt.Errorf("network collector not implemented")
}

type GPU struct{}

func (GPU) Name() string            { return "gpu" }
func (GPU) RequiredTools() []string { return []string{"nvidia-smi"} }
func (GPU) Collect(context.Context, contract.Mode) (*contract.Module, error) {
	return nil, fmt.Errorf("gpu collector not implemented")
}

type BMC struct{}

func (BMC) Name() string            { return "bmc" }
func (BMC) RequiredTools() []string { return []string{"ipmitool"} }
func (BMC) Collect(context.Context, contract.Mode) (*contract.Module, error) {
	return nil, fmt.Errorf("bmc collector not implemented")
}

type RAID struct{}

func (RAID) Name() string            { return "raid" }
func (RAID) RequiredTools() []string { return []string{"storcli"} }
func (RAID) Collect(context.Context, contract.Mode) (*contract.Module, error) {
	return nil, fmt.Errorf("raid collector not implemented")
}

type Motherboard struct{}

func (Motherboard) Name() string            { return "motherboard" }
func (Motherboard) RequiredTools() []string { return []string{"dmidecode"} }
func (Motherboard) Collect(context.Context, contract.Mode) (*contract.Module, error) {
	return nil, fmt.Errorf("motherboard collector not implemented")
}
