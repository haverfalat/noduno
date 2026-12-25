//go:build !darwin && !linux && !windows

package sysmgmt

import (
	"fmt"
	"noduno/pkg/protocol"
)

func ListServices() ([]protocol.ServiceInfo, error)         { return nil, fmt.Errorf("unsupported") }
func ControlService(string, string) error                   { return fmt.Errorf("unsupported") }
func SetServiceStartup(string, string) error                { return fmt.Errorf("unsupported") }
func ListRegistryKey(string) (*protocol.RegistryKey, error) { return nil, fmt.Errorf("unsupported") }
func SetRegistryValue(string, string, string, string) error { return fmt.Errorf("unsupported") }
func DeleteRegistryEntry(string, string) error              { return fmt.Errorf("unsupported") }
func CreateRegistryKey(string) error                        { return fmt.Errorf("unsupported") }
func SearchRegistry(string, string) ([]string, error)       { return nil, fmt.Errorf("unsupported") }
func ExportRegistry(string) (string, error)                 { return "", fmt.Errorf("unsupported") }
func DiscoverHardware() protocol.HardwareInventory          { return protocol.HardwareInventory{} }
func OpticalControl(string, bool) error                     { return fmt.Errorf("unsupported") }
