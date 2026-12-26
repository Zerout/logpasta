package main

import (
	"testing"
	"time"
)

func TestParseExpireAfter(t *testing.T) {
	for value, want := range map[string]time.Duration{
		"0": 0, "48h": 48 * time.Hour, " 30d ": 30 * 24 * time.Hour, "2D": 48 * time.Hour, "1h30m": 90 * time.Minute, "1m": time.Minute,
	} {
		got, err := parseExpireAfter(value)
		if err != nil || got == nil || *got != want {
			t.Errorf("%q: got=%v, error=%v, want=%v", value, got, err, want)
		}
	}
	if got, err := parseExpireAfter(""); got != nil || err != nil {
		t.Errorf("empty value: got=%v, error=%v, want the default", got, err)
	}
	for _, value := range []string{"48", "-48h", "-2d", "0d", "0h", "59s", "never", "2w", "d", "1.5d", "36501d", "999999999999999999d", "9999999999h", `"48h"`} {
		if got, err := parseExpireAfter(value); err == nil {
			t.Errorf("%q: got=%v, want an error", value, *got)
		}
	}
}

func TestParseMaxTotalSize(t *testing.T) {
	for value, want := range map[string]int64{"0": 0, " 2048 ": 2048 * bytesPerMiB} {
		got, err := parseMaxTotalSize(value)
		if err != nil || got == nil || *got != want {
			t.Errorf("%q: got=%v, error=%v, want=%v", value, got, err, want)
		}
	}
	if got, err := parseMaxTotalSize(""); got != nil || err != nil {
		t.Errorf("empty value: got=%v, error=%v, want the default", got, err)
	}
	for _, value := range []string{"-1", "2G", "2048MiB", "1.5", "9999999999999999", "unlimited"} {
		if got, err := parseMaxTotalSize(value); err == nil {
			t.Errorf("%q: got=%v, want an error", value, *got)
		}
	}
}
