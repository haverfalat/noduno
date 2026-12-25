package scheduler

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/robfig/cron/v3"
)

var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

func ComputeNextRun(schedType, expr, tz string, from time.Time) (*time.Time, error) {
	loc := time.UTC
	if tz != "" {
		l, err := time.LoadLocation(tz)
		if err != nil {
			return nil, fmt.Errorf("invalid timezone %q: %w", tz, err)
		}
		loc = l
	}
	now := from.In(loc)
	switch schedType {
	case "once":
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04"} {
			if t, err := time.ParseInLocation(layout, strings.TrimSpace(expr), loc); err == nil {
				u := t.UTC()
				return &u, nil
			}
		}
		return nil, fmt.Errorf("invalid once timestamp (use YYYY-MM-DD HH:MM)")
	case "interval":
		d, err := time.ParseDuration(strings.TrimSpace(expr))
		if err != nil || d < time.Minute {
			return nil, fmt.Errorf("invalid interval (min 1m, e.g. 15m, 1h)")
		}
		u := now.Add(d).UTC()
		return &u, nil
	case "daily":
		parts := strings.Split(strings.TrimSpace(expr), ":")
		if len(parts) != 2 {
			return nil, fmt.Errorf("daily format must be HH:MM")
		}
		h, hourErr := strconv.Atoi(parts[0])
		m, minuteErr := strconv.Atoi(parts[1])
		if hourErr != nil || minuteErr != nil || h < 0 || h > 23 || m < 0 || m > 59 {
			return nil, fmt.Errorf("daily format must be HH:MM")
		}
		next := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, loc)
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		u := next.UTC()
		return &u, nil
	case "weekly":
		u := now.AddDate(0, 0, 7).UTC()
		return &u, nil
	case "monthly":
		u := now.AddDate(0, 1, 0).UTC()
		return &u, nil
	case "cron":
		sched, err := cronParser.Parse(strings.TrimSpace(expr))
		if err != nil {
			return nil, fmt.Errorf("invalid cron expression: %w", err)
		}
		u := sched.Next(now).UTC()
		if u.IsZero() {
			return nil, fmt.Errorf("cron expression has no upcoming occurrence")
		}
		return &u, nil
	default:
		return nil, fmt.Errorf("unsupported schedule type: %s", schedType)
	}
}
