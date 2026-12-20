//go:build !darwin && !linux && !windows

package main

import (
	"fmt"
	"noduno/internal/protocol"
)

func listServices() ([]protocol.ServiceInfo, error)          { return nil, fmt.Errorf("unsupported") }
func controlService(string, string) error                    { return fmt.Errorf("unsupported") }
func setServiceStartup(string, string) error                 { return fmt.Errorf("unsupported") }
func listRegistryKey(string) (*protocol.RegistryKey, error)  { return nil, fmt.Errorf("unsupported") }
func setRegistryValue(string, string, string, string) error  { return fmt.Errorf("unsupported") }
func deleteRegistryEntry(string, string) error               { return fmt.Errorf("unsupported") }
func createRegistryKey(string) error                         { return fmt.Errorf("unsupported") }
func searchRegistry(string, string) ([]string, error)        { return nil, fmt.Errorf("unsupported") }
func exportRegistry(string) (string, error)                  { return "", fmt.Errorf("unsupported") }
func discoverHardware() protocol.HardwareInventory           { return protocol.HardwareInventory{} }
func opticalControl(string, bool) error                      { return fmt.Errorf("unsupported") }
