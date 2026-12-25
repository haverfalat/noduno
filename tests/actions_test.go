package tests

import (
	"encoding/json"
	"slices"
	"testing"

	"noduno/pkg/core/actions"
	"noduno/pkg/core/capabilities"
	"noduno/pkg/core/events"
	"noduno/pkg/core/permissions"
)

func TestActionCatalogConsistency(t *testing.T) {
	cat := actions.Catalog()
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
			t.Errorf("action %s missing required metadata", a.ID)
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

		raw, err := json.Marshal(a)
		if err != nil {
			t.Fatalf("marshal action %s: %v", a.ID, err)
		}
		var roundTrip actions.ActionDef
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
	for _, a := range actions.Scheduleable() {
		if forbiddenCaps[a.RequiredCapability] {
			t.Errorf("interactive action %s (%s) must not be schedule-eligible", a.ID, a.RequiredCapability)
		}
	}
}

func TestValidateActionParams(t *testing.T) {
	if err := actions.ValidateParams("unknown.action", nil); err == nil {
		t.Error("expected error for unknown action")
	}
	if err := actions.ValidateParams("svc.restart", map[string]string{}); err == nil {
		t.Error("expected error for missing required service param")
	}
	if err := actions.ValidateParams("svc.restart", map[string]string{"service": "nginx"}); err != nil {
		t.Errorf("unexpected error for valid svc.restart: %v", err)
	}
	if err := actions.ValidateParams("cfg.agent", map[string]string{"heartbeat": "5", "monitor": "30"}); err != nil {
		t.Errorf("unexpected error for valid cfg.agent: %v", err)
	}
}
