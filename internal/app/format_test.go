package app

import (
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
)

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "0s"},
		{-time.Second, "0s"},
		{12 * time.Second, "12s"},
		{90 * time.Second, "1m 30s"},
		{2*time.Hour + 5*time.Minute, "2h 5m"},
		{49*time.Hour + 30*time.Minute, "2d 1h 30m"},
	}
	for _, tc := range cases {
		if got := formatDuration(tc.d); got != tc.want {
			t.Errorf("formatDuration(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestFormatUptime(t *testing.T) {
	now := time.Date(2026, 1, 2, 5, 0, 0, 0, time.UTC)
	started := now.Add(-(2*time.Hour + 5*time.Minute)).Format(time.RFC3339Nano)

	cases := []struct {
		name string
		st   *container.State
		want string
	}{
		{"running", &container.State{Running: true, StartedAt: started}, "2h 5m"},
		{"not running", &container.State{Running: false, StartedAt: started}, "—"},
		{"nil state", nil, "—"},
		{"empty started", &container.State{Running: true}, "—"},
		{"unparsable started", &container.State{Running: true, StartedAt: "not a time"}, "—"},
	}
	for _, tc := range cases {
		if got := formatUptime(tc.st, now); got != tc.want {
			t.Errorf("%s: formatUptime = %q, want %q", tc.name, got, tc.want)
		}
	}
}
