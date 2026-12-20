package limit

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func statusFor(handler http.Handler, remoteAddr string) int {
	req := httptest.NewRequest(http.MethodPut, "/", nil)
	req.RemoteAddr = remoteAddr
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder.Code
}

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}

func TestLimitClientAddress(t *testing.T) {
	for _, tt := range []struct {
		description          string
		firstAddress         string
		secondAddress        string
		perMinuteLimit       int
		firstStatusExpected  int
		secondStatusExpected int
	}{
		{
			description:          "IPv4 with port and bare address share a key",
			firstAddress:         "192.0.2.1:1000",
			secondAddress:        "192.0.2.1",
			perMinuteLimit:       1,
			firstStatusExpected:  http.StatusOK,
			secondStatusExpected: http.StatusTooManyRequests,
		},
		{
			description:          "IPv6 with port and bare address share a key",
			firstAddress:         "[2001:db8::1]:1000",
			secondAddress:        "2001:db8::1",
			perMinuteLimit:       1,
			firstStatusExpected:  http.StatusOK,
			secondStatusExpected: http.StatusTooManyRequests,
		},
		{
			description:          "same IPv4 on different ports is limited together",
			firstAddress:         "192.0.2.2:1000",
			secondAddress:        "192.0.2.2:2000",
			perMinuteLimit:       1,
			firstStatusExpected:  http.StatusOK,
			secondStatusExpected: http.StatusTooManyRequests,
		},
		{
			description:          "canonical IPv6 variants share a key",
			firstAddress:         "[2001:0db8:0:0:0:0:0:1]:1000",
			secondAddress:        "2001:db8::1",
			perMinuteLimit:       1,
			firstStatusExpected:  http.StatusOK,
			secondStatusExpected: http.StatusTooManyRequests,
		},
		{
			description:          "mapped IPv4 shares a key with IPv4",
			firstAddress:         "192.0.2.3:1000",
			secondAddress:        "[::ffff:192.0.2.3]:2000",
			perMinuteLimit:       1,
			firstStatusExpected:  http.StatusOK,
			secondStatusExpected: http.StatusTooManyRequests,
		},
		{
			description:          "addresses in the same IPv6 /64 share a limit",
			firstAddress:         "[2001:db8:1:2::1]:1000",
			secondAddress:        "[2001:db8:1:2:ffff:ffff:ffff:fffe]:1000",
			perMinuteLimit:       1,
			firstStatusExpected:  http.StatusOK,
			secondStatusExpected: http.StatusTooManyRequests,
		},
		{
			description:          "different IPv6 /64s have separate limits",
			firstAddress:         "[2001:db8:1:2::1]:1000",
			secondAddress:        "[2001:db8:1:3::1]:1000",
			perMinuteLimit:       1,
			firstStatusExpected:  http.StatusOK,
			secondStatusExpected: http.StatusOK,
		},
		{
			description:          "zoned link-local IPv6 addresses are accepted",
			firstAddress:         "[fe80::1%eth0]:1000",
			secondAddress:        "[fe80::2%eth0]:1000",
			perMinuteLimit:       1,
			firstStatusExpected:  http.StatusOK,
			secondStatusExpected: http.StatusTooManyRequests,
		},
		{
			description:          "different IPs have separate limits",
			firstAddress:         "192.0.2.4:1000",
			secondAddress:        "192.0.2.5:1000",
			perMinuteLimit:       1,
			firstStatusExpected:  http.StatusOK,
			secondStatusExpected: http.StatusOK,
		},
		{
			description:          "malformed addresses return server errors",
			firstAddress:         "not-an-address",
			secondAddress:        "still-not-an-address",
			perMinuteLimit:       1,
			firstStatusExpected:  http.StatusInternalServerError,
			secondStatusExpected: http.StatusInternalServerError,
		},
		{
			description:          "disabled limiter permits addresses regardless of format",
			firstAddress:         "not-an-address",
			secondAddress:        "192.0.2.1",
			perMinuteLimit:       RateLimitingDisabled,
			firstStatusExpected:  http.StatusOK,
			secondStatusExpected: http.StatusOK,
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			handler := New(tt.perMinuteLimit).Limit(okHandler())

			if got, want := statusFor(handler, tt.firstAddress), tt.firstStatusExpected; got != want {
				t.Fatalf("first request (%q): got status %d, want %d", tt.firstAddress, got, want)
			}
			if got, want := statusFor(handler, tt.secondAddress), tt.secondStatusExpected; got != want {
				t.Fatalf("second request (%q): got status %d, want %d", tt.secondAddress, got, want)
			}
		})
	}
}

func TestZeroValueLimiterIsDisabled(t *testing.T) {
	var limiter IPRateLimiter
	handler := limiter.Limit(okHandler())
	for i := 0; i < 3; i++ {
		if got, want := statusFor(handler, "192.0.2.1:1000"), http.StatusOK; got != want {
			t.Fatalf("request %d: status=%d, want=%d", i, got, want)
		}
	}
}

func TestLimiterKeepsBurstThenOnePerMinuteSemantics(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	limiter := newWithClock(3, func() time.Time { return now })
	handler := limiter.Limit(okHandler())

	for i := 0; i < 3; i++ {
		if got, want := statusFor(handler, "192.0.2.1:1"), http.StatusOK; got != want {
			t.Fatalf("burst request %d: status=%d, want=%d", i, got, want)
		}
	}
	if got, want := statusFor(handler, "192.0.2.1:1"), http.StatusTooManyRequests; got != want {
		t.Fatalf("request after burst: status=%d, want=%d", got, want)
	}

	now = now.Add(time.Minute)
	if got, want := statusFor(handler, "192.0.2.1:1"), http.StatusOK; got != want {
		t.Fatalf("request a minute later: status=%d, want=%d", got, want)
	}
	if got, want := statusFor(handler, "192.0.2.1:1"), http.StatusTooManyRequests; got != want {
		t.Fatalf("second request a minute later: status=%d, want=%d", got, want)
	}
}

func TestLimiterForgetsIdleClients(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	limiter := newWithClock(2, func() time.Time { return now })
	handler := limiter.Limit(okHandler())

	// Client A drains its bucket.
	statusFor(handler, "192.0.2.1:1")
	statusFor(handler, "192.0.2.1:1")
	if got, want := limiter.clientCount(), 1; got != want {
		t.Fatalf("clients=%d, want=%d", got, want)
	}

	// One minute later, A's bucket is not full yet, so A must still be
	// tracked and limited.
	now = now.Add(time.Minute)
	statusFor(handler, "192.0.2.2:1")
	if got, want := limiter.clientCount(), 2; got != want {
		t.Fatalf("clients after 1 minute=%d, want=%d", got, want)
	}

	// After perMinuteLimit minutes without requests, A's bucket would be full
	// again, so forgetting A doesn't change its limit. B has only been idle for
	// 90 seconds, so it must still be tracked.
	now = now.Add(90 * time.Second)
	statusFor(handler, "192.0.2.3:1")
	if got, want := limiter.clientCount(), 2; got != want {
		t.Fatalf("clients after A went idle=%d, want=%d (A forgotten, B and C kept)", got, want)
	}
	if got, want := statusFor(handler, "192.0.2.1:1"), http.StatusOK; got != want {
		t.Fatalf("A after idling: status=%d, want=%d", got, want)
	}
	if got, want := statusFor(handler, "192.0.2.1:1"), http.StatusOK; got != want {
		t.Fatalf("A second request after idling: status=%d, want=%d (full burst)", got, want)
	}
	if got, want := statusFor(handler, "192.0.2.1:1"), http.StatusTooManyRequests; got != want {
		t.Fatalf("A third request after idling: status=%d, want=%d", got, want)
	}
}

func TestLimiterMemoryStaysBoundedUnderAddressRotation(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	limiter := newWithClock(1, func() time.Time { return now })
	handler := limiter.Limit(okHandler())

	// An attacker rotating through addresses within one IPv6 /64 only ever
	// creates one entry.
	for i := 0; i < 1000; i++ {
		statusFor(handler, "[2001:db8:5:5:"+hex4(i)+"::1]:1")
	}
	if got, want := limiter.clientCount(), 1; got != want {
		t.Fatalf("clients after rotating within a /64=%d, want=%d", got, want)
	}

	// Many distinct IPv4 addresses are forgotten once they go idle.
	for i := 0; i < 200; i++ {
		statusFor(handler, "198.51.100."+itoa(i)+":1")
	}
	now = now.Add(5 * time.Minute)
	statusFor(handler, "192.0.2.9:1")
	if got, want := limiter.clientCount(), 1; got != want {
		t.Fatalf("clients after idle sweep=%d, want=%d", got, want)
	}
}

func hex4(i int) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[(i>>12)&0xf], digits[(i>>8)&0xf], digits[(i>>4)&0xf], digits[i&0xf]})
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for ; i > 0; i /= 10 {
		b = append([]byte{byte('0' + i%10)}, b...)
	}
	return string(b)
}
