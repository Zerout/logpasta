package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	minExpireAfter = time.Minute
	maxExpireDays  = 100 * 365
)

// parseExpireAfter reads LP_EXPIRE_AFTER, such as "48h" or "30d". It returns nil
// if the variable isn't set, and 0 if pastes never expire.
func parseExpireAfter(value string) (*time.Duration, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return nil, nil
	}
	var expireAfter time.Duration
	if value == "0" {
		return &expireAfter, nil
	}

	var err error
	if days, ok := strings.CutSuffix(value, "d"); ok {
		var n int
		n, err = strconv.Atoi(days)
		if n > maxExpireDays {
			err = strconv.ErrRange
		}
		expireAfter = time.Duration(n) * 24 * time.Hour
	} else {
		expireAfter, err = time.ParseDuration(value)
	}
	if err != nil || expireAfter < minExpireAfter {
		// A mistake must not delete pastes too early, so don't guess.
		return nil, fmt.Errorf("the environment variable LP_EXPIRE_AFTER has the invalid value %q. "+
			"It must be a time of at least one minute, such as 48h or 30d, or 0 to keep pastes forever", value)
	}
	return &expireAfter, nil
}

// parseMaxTotalSize reads LP_MAX_TOTAL_SIZE, which is in MiB, and returns bytes.
// It returns nil if the variable isn't set, and 0 if there is no limit.
func parseMaxTotalSize(value string) (*int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	size, err := strconv.ParseInt(value, 10, 64)
	if err != nil || size < 0 || size > math.MaxInt64/bytesPerMiB {
		return nil, fmt.Errorf("the environment variable LP_MAX_TOTAL_SIZE has the invalid value %q. "+
			"It must be a whole number of MiB, such as 2048, or 0 for no limit", value)
	}
	size *= bytesPerMiB
	return &size, nil
}
