package tests

import (
	"testing"
	"time"

	"noduno/internal/api/scheduler"
)

func TestScheduleNextRunValidation(t *testing.T) {
	from := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		kind, expr, zone string
	}{
		{"daily", "word:30", "UTC"},
		{"daily", "09:word", "UTC"},
		{"daily", "24:00", "UTC"},
		{"daily", "09:60", "UTC"},
		{"daily", "09:30", "Invalid/Zone"},
		{"cron", "0 0 31 2 *", "UTC"},
	} {
		t.Run(tc.kind+"/"+tc.expr+"/"+tc.zone, func(t *testing.T) {
			if next, err := scheduler.ComputeNextRun(tc.kind, tc.expr, tc.zone, from); err == nil {
				t.Fatalf("invalid schedule returned %v", next)
			}
		})
	}

	got, err := scheduler.ComputeNextRun("daily", "09:30", "America/New_York", from)
	want := from.Add(2*time.Hour + 30*time.Minute)
	if err != nil || got == nil || !got.Equal(want) {
		t.Fatalf("next run = %v, %v, want %v", got, err, want)
	}
}
