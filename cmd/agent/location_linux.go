//go:build linux

package main

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"time"

	"noduno/internal/protocol"
)

func getDeviceLocation() protocol.LocationInfo {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "gpspipe", "-w", "-n", "5").Output()
	if err != nil {
		return protocol.LocationInfo{
			Available:        false,
			Source:           "unavailable",
			Provider:         "gpsd",
			PermissionStatus: "no_gps_provider",
			Error:            "No native GPS/gpsd receiver available on this Linux host",
		}
	}
	for _, line := range strings.Split(string(out), "\n") {
		var tpv struct {
			Class string  `json:"class"`
			Lat   float64 `json:"lat"`
			Lon   float64 `json:"lon"`
			Alt   float64 `json:"alt"`
			Epx   float64 `json:"epx"`
			Speed float64 `json:"speed"`
			Track float64 `json:"track"`
			Time  string  `json:"time"`
		}
		if json.Unmarshal([]byte(line), &tpv) == nil && tpv.Class == "TPV" && (tpv.Lat != 0 || tpv.Lon != 0) {
			return protocol.LocationInfo{
				Available: true, Latitude: tpv.Lat, Longitude: tpv.Lon, AltitudeM: tpv.Alt,
				AccuracyM: tpv.Epx, SpeedMS: tpv.Speed, Heading: tpv.Track,
				Timestamp: tpv.Time, Source: "gps", Provider: "gpsd (GNSS/GPS)", PermissionStatus: "granted",
			}
		}
	}
	return protocol.LocationInfo{
		Available: false, Source: "unavailable", Provider: "gpsd", PermissionStatus: "no_fix",
		Error: "gpsd returned no satellite fix",
	}
}
