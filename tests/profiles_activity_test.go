package tests

import (
	"os"
	"path/filepath"
	"testing"

	"noduno/pkg/core/configuration"
	"noduno/pkg/deployment"
	"noduno/pkg/protocol"
)

func TestResolveEffectiveConfigPrecedence(t *testing.T) {
	def := configuration.DefaultAgentConfig()
	if def.AppsLogEnabled || def.DiskLogEnabled || def.ScreenshotsEnabled {
		t.Fatalf("expected activity logs disabled by default for backward compatibility")
	}

	prof := configuration.DefaultAgentConfig()
	prof.AppsLogEnabled = true
	prof.AppsMinUsageSec = 10
	prof.DiskLogEnabled = true
	prof.ScreenshotsEnabled = true
	prof.ScreenshotIntervalSec = 45

	eff := configuration.ResolveEffective(&prof, nil)
	if !eff.AppsLogEnabled || !eff.DiskLogEnabled || !eff.ScreenshotsEnabled {
		t.Fatalf("expected profile settings applied, got %+v", eff)
	}
	if eff.AppsMinUsageSec != 10 || eff.ScreenshotIntervalSec != 45 {
		t.Fatalf("expected profile intervals applied, got %+v", eff)
	}

	shotsOff := false
	minUsage := 25
	ov := &protocol.AgentConfigOverride{
		ScreenshotsEnabled: &shotsOff,
		AppsMinUsageSec:    &minUsage,
	}
	eff2 := configuration.ResolveEffective(&prof, ov)
	if eff2.ScreenshotsEnabled {
		t.Fatalf("expected device override to disable screenshots")
	}
	if !eff2.AppsLogEnabled || !eff2.DiskLogEnabled {
		t.Fatalf("expected non-overridden profile fields preserved")
	}
	if eff2.AppsMinUsageSec != 25 || eff2.ScreenshotIntervalSec != 45 {
		t.Fatalf("expected override minUsage=25 and profile freq=45, got %+v", eff2)
	}
	if !prof.ScreenshotsEnabled {
		t.Fatalf("expected shared profile struct not mutated by device override")
	}
}

func TestValidateAgentConfigBounds(t *testing.T) {
	cfg := configuration.DefaultAgentConfig()
	if err := configuration.ValidateAgentConfig(cfg); err != nil {
		t.Fatalf("default config should be valid: %v", err)
	}

	bad := cfg
	bad.AppsMinUsageSec = -1
	if err := configuration.ValidateAgentConfig(bad); err == nil {
		t.Fatalf("expected error for negative apps min usage")
	}

	bad = cfg
	bad.ScreenshotIntervalSec = 5
	if err := configuration.ValidateAgentConfig(bad); err == nil {
		t.Fatalf("expected error for screenshot interval below minimum")
	}
}

func TestEmbeddedConfigRoundTripWithProfile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "base.bin")
	dst := filepath.Join(dir, "stamped.bin")
	if err := os.WriteFile(src, []byte("fake-agent-binary-content"), 0o755); err != nil {
		t.Fatal(err)
	}
	want := deployment.EmbeddedConfig{
		Server:         "https://example.test",
		Token:          "group-secret-123",
		Version:        "1.0.36",
		ProfileID:      42,
		ProfileVersion: 3,
		InstallID:      "inst-abc",
	}
	if err := deployment.WriteEmbeddedConfig(src, dst, want); err != nil {
		t.Fatal(err)
	}
	got, ok := deployment.ReadEmbeddedConfig(dst)
	if !ok {
		t.Fatalf("expected embedded config to be read")
	}
	if got != want {
		t.Fatalf("mismatch: got %+v want %+v", got, want)
	}
}

func TestMultiServerInstanceIsolation(t *testing.T) {
	idA := deployment.InstanceID("https://prod.example.com/")
	idA2 := deployment.InstanceID("HTTPS://PROD.EXAMPLE.COM")
	idB := deployment.InstanceID("http://10.0.0.67:8787")
	if idA == "" || idB == "" {
		t.Fatalf("expected non-empty instance IDs")
	}
	if idA != idA2 {
		t.Fatalf("expected normalized server URLs to produce identical instance ID: %s vs %s", idA, idA2)
	}
	if idA == idB {
		t.Fatalf("expected distinct servers to produce distinct instance IDs")
	}
	if deployment.InstanceRoot(idA, false) == deployment.InstanceRoot(idB, false) {
		t.Fatalf("expected distinct instance root directories")
	}
}
