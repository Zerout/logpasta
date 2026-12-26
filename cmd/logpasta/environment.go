package main

import (
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"
)

// flagVariables names the environment variable that sets each command-line flag.
// For containers, environment variables are easier to manage than flags.
var flagVariables = map[string]string{
	"title":          "LP_TITLE",
	"subtitle":       "LP_SUBTITLE",
	"footer":         "LP_FOOTER",
	"showdocs":       "LP_SHOW_DOCS",
	"perminutelimit": "LP_PER_MINUTE_LIMIT",
	"maxsize":        "LP_MAX_SIZE",
}

// otherVariables are LogPasta's environment variables that don't have a flag.
var otherVariables = []string{"LP_BEHIND_PROXY", "LP_CLIENT_IP_HEADER", "LP_BASE_URL", "LP_EXPIRE_AFTER", "LP_MAX_TOTAL_SIZE"}

// setFlagsFromEnvironment sets each flag that has a value in the environment.
// Call it before parsing the command line, so that flags take precedence.
func setFlagsFromEnvironment(flags *flag.FlagSet, getenv func(string) string) error {
	var errs []error
	flags.VisitAll(func(f *flag.Flag) {
		variable, ok := flagVariables[f.Name]
		if !ok {
			return
		}
		f.Usage += fmt.Sprintf(" (environment variable: %s)", variable)

		// Docker Compose passes on variables without a value as empty.
		value := getenv(variable)
		if value == "" {
			return
		}
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
			value = normalizeBool(value)
		}
		if err := flags.Set(f.Name, value); err != nil {
			errs = append(errs, fmt.Errorf("the environment variable %s has the invalid value %q", variable, value))
		}
	})
	return errors.Join(errs...)
}

// normalizeBool translates words such as "yes" into what the flag package
// understands. It returns anything else unchanged.
func normalizeBool(value string) string {
	switch strings.ToLower(value) {
	case "y", "yes", "on":
		return "true"
	case "n", "no", "off":
		return "false"
	}
	return value
}

// unknownVariables describes environment variables that look like they are meant
// for LogPasta, but don't exist. Otherwise, a typing mistake could go unnoticed,
// for example in the variable for the upload limit.
func unknownVariables(environment []string) []string {
	known := slices.Clone(otherVariables)
	for _, variable := range flagVariables {
		known = append(known, variable)
	}

	var warnings []string
	for _, entry := range environment {
		name, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(name, "LP_") || slices.Contains(known, name) {
			continue
		}
		warning := fmt.Sprintf("ignoring the unknown environment variable %s", name)
		for _, variable := range known {
			if strings.ReplaceAll(name, "_", "") == strings.ReplaceAll(variable, "_", "") {
				warning += fmt.Sprintf(". Did you mean %s?", variable)
			}
		}
		warnings = append(warnings, warning)
	}
	slices.Sort(warnings)
	return warnings
}
