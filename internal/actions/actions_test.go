package actions

import (
	"encoding/json"
	"slices"
	"testing"

	"noduno/internal/capabilities"
	"noduno/internal/events"
	"noduno/internal/permissions"
)

func TestCatalogConsistency(t *testing.T) {
	cat := Catalog()
	if len(cat) == 0 {
		t.Fatal("action catalog must not be empty")
	}

	seen := map[string]bool{}
	validCats := events.Categories()
	for _, a := range cat {
		if a.ID == "" {
			t.Fatal("action with empty ID")
		}
		if seen[a.ID] {
			t.Fatalf("duplicate action ID: %s", a.ID)
		}
		seen[a.ID] = true

		if a.Name == "" || a.Description == "" || a.Category == "" {
			t.Errorf("action %s missing required metadata (name/description/category)", a.ID)
		}
		if a.Version < 1 {
			t.Errorf("action %s must have version >= 1", a.ID)
		}
		if a.RequiredPermission == "" || !permissions.Valid(a.RequiredPermission) {
			t.Errorf("action %s has invalid required permission: %q", a.ID, a.RequiredPermission)
		}
		if a.RequiredCapability != "" && !capabilities.Valid(a.RequiredCapability) {
			t.Errorf("action %s has invalid required capability: %q", a.ID, a.RequiredCapability)
		}
		if !slices.Contains(validCats, a.AuditCategory) {
			t.Errorf("action %s has invalid audit category: %q", a.ID, a.AuditCategory)
		}
		if a.TimeoutSeconds <= 0 {
			t.Errorf("action %s must have positive timeout_seconds", a.ID)
		}

		// Verify parameter uniqueness and valid defaults.
		pSeen := map[string]bool{}
		for _, p := range a.Params {
			if p.Key == "" || p.Label == "" {
				t.Errorf("action %s has param with empty key or label", a.ID)
			}
			if pSeen[p.Key] {
				t.Errorf("action %s has duplicate param key %q", a.ID, p.Key)
			}
			pSeen[p.Key] = true
			if p.Kind == ParamSelect && p.Default != "" && !slices.Contains(p.Options, p.Default) {
				t.Errorf("action %s param %s default %q not in options %v", a.ID, p.Key, p.Default, p.Options)
			}
		}

		// JSON round-trip check for API discovery contract.
		raw, err := json.Marshal(a)
		if err != nil {
			t.Fatalf("marshal action %s: %v", a.ID, err)
		}
		var roundTrip ActionDef
		if err := json.Unmarshal(raw, &roundTrip); err != nil {
			t.Fatalf("unmarshal action %s: %v", a.ID, err)
		}
		if roundTrip.ID != a.ID || len(roundTrip.Params) != len(a.Params) {
			t.Errorf("action %s JSON round-trip mismatch", a.ID)
		}
	}
}

func TestSchedulerEligibilitySafety(t *testing.T) {
	forbiddenCaps := map[string]bool{
		capabilities.CapScreen:       true,
		capabilities.CapMultiMonitor: true,
		capabilities.CapCamera:       true,
		capabilities.CapAudio:        true,
		capabilities.CapClipboard:    true,
		capabilities.CapLocation:     true,
	}
	for _, a := range Scheduleable() {
		if forbiddenCaps[a.RequiredCapability] {
			t.Errorf("interactive/privacy-sensitive action %s (capability %s) must not be schedule-eligible", a.ID, a.RequiredCapability)
		}
		if a.ID == "agent.revoke" || a.ID == "files.upload" || a.ID == "files.download" {
			t.Errorf("action %s must not be schedule-eligible", a.ID)
		}
	}
}

func TestValidateParams(t *testing.T) {
	if err := ValidateParams("unknown.action", nil); err == nil {
		t.Error("expected error for unknown action")
	}
	if err := ValidateParams("svc.restart", map[string]string{}); err == nil {
		t.Error("expected validation error for missing required service param")
	}
	if err := ValidateParams("svc.restart", map[string]string{"service": "nginx"}); err != nil {
		t.Errorf("unexpected error for valid svc.restart: %v", err)
	}
	if err := ValidateParams("cfg.agent", map[string]string{"heartbeat": "1", "monitor": "30"}); err == nil {
		t.Error("expected validation error for out-of-range heartbeat=1")
	}
	if err := ValidateParams("cfg.agent", map[string]string{"heartbeat": "5", "monitor": "30"}); err != nil {
		t.Errorf("unexpected error for valid cfg.agent: %v", err)
	}
	if err := ValidateParams("svc.startup", map[string]string{"service": "ssh", "startup": "invalid"}); err == nil {
		t.Error("expected validation error for invalid select option")
	}
	if err := ValidateParams("term.run", map[string]string{"command": "uptime", "elevated": "maybe"}); err == nil {
		t.Error("expected validation error for invalid bool")
	}
}
