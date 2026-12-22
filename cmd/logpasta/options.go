package main

import (
	"fmt"
	"math"
	"strings"
)

const bytesPerMiB = 1024 * 1024

// optionWarnings describes command-line options that don't do what the operator
// probably intended, which would otherwise go unnoticed. ignored contains the
// arguments left over after parsing the options.
func optionWarnings(ignored []string, perMinuteLimit int, maxPasteMiB int64) []string {
	var warnings []string
	if len(ignored) > 0 {
		// Go stops parsing at the first argument that isn't an option. That
		// includes the "false" in "-showdocs false", so a mistake like that can
		// silently turn off the upload limit that follows it.
		warnings = append(warnings, fmt.Sprintf(
			"ignoring these command-line arguments: %s. Write on/off options with an equals sign, such as -showdocs=false",
			quoteAll(ignored)))
	}
	if perMinuteLimit < 0 {
		warnings = append(warnings, fmt.Sprintf(
			"-perminutelimit is %d, so every upload will be rejected. Use 0 for no limit", perMinuteLimit))
	}
	if maxPasteMiB < 1 || maxPasteMiB > math.MaxInt64/bytesPerMiB {
		warnings = append(warnings, fmt.Sprintf(
			"-maxsize is %d, so every upload will be rejected. Use a size of 1 (MiB) or more", maxPasteMiB))
	}
	return warnings
}

func quoteAll(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = fmt.Sprintf("%q", arg)
	}
	return strings.Join(quoted, " ")
}

// settingsSummary describes the settings in effect, so that operators can check
// in the log whether their options were understood.
func settingsSummary(perMinuteLimit int, maxPasteMiB int64, behindProxy bool, clientIPHeader string) string {
	uploadLimit := "no upload limit"
	if perMinuteLimit != 0 {
		uploadLimit = fmt.Sprintf("upload limit %d per client", perMinuteLimit)
	}
	proxy := "not behind a proxy"
	if behindProxy {
		proxy = "behind a proxy that reports client IPs in X-Forwarded-For or X-Real-IP"
		if clientIPHeader != "" {
			proxy = fmt.Sprintf("behind a proxy that reports client IPs in %s", clientIPHeader)
		}
	}
	return fmt.Sprintf("Settings: pastes up to %d MiB, %s, %s", maxPasteMiB, uploadLimit, proxy)
}
