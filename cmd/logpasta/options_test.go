package main

import (
	"strings"
	"testing"
)

func TestOptionWarnings(t *testing.T) {
	for _, tt := range []struct {
		description    string
		ignored        []string
		perMinuteLimit int
		maxPasteMiB    int64
		want           []string
	}{
		{
			description:    "valid options",
			perMinuteLimit: 10,
			maxPasteMiB:    2,
		},
		{
			description:    "rate limiting turned off",
			perMinuteLimit: 0,
			maxPasteMiB:    2,
		},
		{
			description:    "options after a stray argument",
			ignored:        []string{"false", "-perminutelimit", "5"},
			perMinuteLimit: 0,
			maxPasteMiB:    2,
			want:           []string{`"false" "-perminutelimit" "5"`},
		},
		{
			description:    "negative upload limit",
			perMinuteLimit: -5,
			maxPasteMiB:    2,
			want:           []string{"-perminutelimit is -5"},
		},
		{
			description: "zero paste size",
			maxPasteMiB: 0,
			want:        []string{"-maxsize is 0"},
		},
		{
			description: "negative paste size",
			maxPasteMiB: -1,
			want:        []string{"-maxsize is -1"},
		},
		{
			description: "paste size that overflows when converted to bytes",
			maxPasteMiB: 99999999999999,
			want:        []string{"-maxsize is 99999999999999"},
		},
		{
			description:    "several mistakes",
			ignored:        []string{"typo"},
			perMinuteLimit: -1,
			maxPasteMiB:    -1,
			want:           []string{`"typo"`, "-perminutelimit is -1", "-maxsize is -1"},
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			got := optionWarnings(tt.ignored, tt.perMinuteLimit, tt.maxPasteMiB)
			if len(got) != len(tt.want) {
				t.Fatalf("got %d warnings %q, want %d", len(got), got, len(tt.want))
			}
			for i, want := range tt.want {
				if !strings.Contains(got[i], want) {
					t.Errorf("warning %q does not contain %q", got[i], want)
				}
			}
		})
	}
}

func TestSettingsSummary(t *testing.T) {
	for _, tt := range []struct {
		description    string
		perMinuteLimit int
		behindProxy    bool
		clientIPHeader string
		want           string
	}{
		{
			description: "defaults",
			want:        "Settings: pastes up to 2 MiB, no upload limit, not behind a proxy",
		},
		{
			description:    "upload limit behind a proxy",
			perMinuteLimit: 10,
			behindProxy:    true,
			clientIPHeader: "X-Real-IP",
			want:           "Settings: pastes up to 2 MiB, upload limit 10 per client, behind a proxy that reports client IPs in X-Real-IP",
		},
		{
			description: "proxy without a client IP header",
			behindProxy: true,
			want:        "Settings: pastes up to 2 MiB, no upload limit, behind a proxy that reports client IPs in X-Forwarded-For or X-Real-IP",
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			if got := settingsSummary(tt.perMinuteLimit, 2, tt.behindProxy, tt.clientIPHeader); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}
