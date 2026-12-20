//go:build windows

package main

import (
	"encoding/json"
	"os/exec"
	"time"

	"noduno/internal/protocol"
)

func getDeviceLocation() protocol.LocationInfo {
	ps := `
Add-Type -AssemblyName System.Device
$w = New-Object System.Device.Location.GeoCoordinateWatcher
$w.Start()
$end = (Get-Date).AddSeconds(6)
while (($w.Status -ne 'Ready') -and ($w.Permission -ne 'Denied') -and ((Get-Date) -lt $end)) { Start-Sleep -Milliseconds 150 }
$p = $w.Position.Location
$res = @{
  perm = $w.Permission.ToString()
  status = $w.Status.ToString()
  unknown = $p.IsUnknown
  lat = $p.Latitude
  lon = $p.Longitude
  alt = $p.Altitude
  acc = $p.HorizontalAccuracy
  speed = $p.Speed
  course = $p.Course
}
$w.Stop()
$res | ConvertTo-Json -Compress
`
	out, err := exec.Command("powershell", "-NoProfile", "-Command", ps).Output()
	if err != nil {
		return protocol.LocationInfo{Available: false, Source: "unavailable", Provider: "Windows Location", Error: err.Error()}
	}
	var raw struct {
		Perm, Status                    string
		Unknown                         bool
		Lat, Lon, Alt, Acc, Speed, Course float64
	}
	if json.Unmarshal(out, &raw) != nil || raw.Unknown {
		errMsg := "Windows Location unavailable (status: " + raw.Status + ", permission: " + raw.Perm + ")"
		return protocol.LocationInfo{Available: false, Source: "unavailable", Provider: "Windows Location", PermissionStatus: raw.Perm, Error: errMsg}
	}
	src := "network"
	if raw.Acc > 0 && raw.Acc <= 25 {
		src = "gps"
	}
	return protocol.LocationInfo{
		Available: true, Latitude: raw.Lat, Longitude: raw.Lon, AltitudeM: raw.Alt,
		AccuracyM: raw.Acc, SpeedMS: raw.Speed, Heading: raw.Course,
		Timestamp: time.Now().UTC().Format(time.RFC3339), Source: src,
		Provider: "Windows Location Service", PermissionStatus: raw.Perm,
	}
}
