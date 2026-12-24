package main

import (
	"fmt"
	"net/url"
	"strings"
)

// parseBaseURL checks the value of LP_BASE_URL, and returns it without a slash at
// the end. The setting is optional, so the value may be empty.
//
// It must not contain a path, because the homepage expects its scripts and
// styles at the top level of the host.
func parseBaseURL(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if u, err := url.Parse(value); err == nil && u.Hostname() != "" && (u.Scheme == "http" || u.Scheme == "https") {
		baseURL := u.Scheme + "://" + u.Host
		if strings.EqualFold(strings.TrimSuffix(value, "/"), baseURL) {
			return baseURL, nil
		}
	}
	return "", fmt.Errorf(
		"the environment variable LP_BASE_URL has the invalid value %q. It must look like https://paste.example.com, without a path", value)
}
