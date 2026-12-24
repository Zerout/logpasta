package handlers

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Zerout/logpasta/limit"
)

func TestProxyIPHeadersHandler(t *testing.T) {
	const peer = "192.0.2.1:1234"
	for _, tt := range []struct {
		description    string
		clientIPHeader string
		headers        map[string][]string
		remoteAddrWant string
	}{
		{
			description:    "requests without proxy headers keep the peer address",
			remoteAddrWant: peer,
		},
		{
			description:    "single forwarded-for address",
			headers:        map[string][]string{"X-Forwarded-For": {"198.51.100.1"}},
			remoteAddrWant: "198.51.100.1:0",
		},
		{
			description:    "uses the address the proxy appended, not one the client sent",
			headers:        map[string][]string{"X-Forwarded-For": {"203.0.113.66, 198.51.100.1"}},
			remoteAddrWant: "198.51.100.1:0",
		},
		{
			description:    "forwarded-for entries without spaces",
			headers:        map[string][]string{"X-Forwarded-For": {"203.0.113.66,198.51.100.1"}},
			remoteAddrWant: "198.51.100.1:0",
		},
		{
			description:    "forwarded-for split across header lines uses the last entry",
			headers:        map[string][]string{"X-Forwarded-For": {"203.0.113.66", "198.51.100.1"}},
			remoteAddrWant: "198.51.100.1:0",
		},
		{
			description:    "an invalid rightmost entry keeps the peer instead of trusting earlier entries",
			headers:        map[string][]string{"X-Forwarded-For": {"198.51.100.1, garbage"}},
			remoteAddrWant: peer,
		},
		{
			description:    "forwarded-for address with a port",
			headers:        map[string][]string{"X-Forwarded-For": {"198.51.100.1:5555"}},
			remoteAddrWant: "198.51.100.1:0",
		},
		{
			description:    "forwarded-for IPv6 address",
			headers:        map[string][]string{"X-Forwarded-For": {"2001:db8::1"}},
			remoteAddrWant: "[2001:db8::1]:0",
		},
		{
			description:    "forwarded-for bracketed IPv6 address with a port",
			headers:        map[string][]string{"X-Forwarded-For": {"[2001:db8::1]:443"}},
			remoteAddrWant: "[2001:db8::1]:0",
		},
		{
			description:    "IPv4-mapped IPv6 address becomes IPv4",
			headers:        map[string][]string{"X-Forwarded-For": {"::ffff:198.51.100.1"}},
			remoteAddrWant: "198.51.100.1:0",
		},
		{
			description:    "real-IP is used when forwarded-for is absent",
			headers:        map[string][]string{"X-Real-Ip": {" 198.51.100.2 "}},
			remoteAddrWant: "198.51.100.2:0",
		},
		{
			description:    "invalid real-IP keeps the peer address",
			headers:        map[string][]string{"X-Real-Ip": {"not-an-ip"}},
			remoteAddrWant: peer,
		},
		{
			description:    "the RFC 7239 Forwarded header alone is ignored",
			headers:        map[string][]string{"Forwarded": {"for=198.51.100.3;proto=https"}},
			remoteAddrWant: peer,
		},
		{
			description: "values that would forge log lines are rejected",
			headers: map[string][]string{
				"X-Forwarded-For": {`1.2.3.4 - - [01/Jan/2026:00:00:00 +0000] "GET /admin HTTP/1.1" 200`},
			},
			remoteAddrWant: peer,
		},
		{
			description: "IPv6 zones are rejected, as they can carry arbitrary text into logs",
			headers: map[string][]string{
				"X-Forwarded-For": {`2001:db8::7%admin "logged in" from [10.0.0.1]`},
			},
			remoteAddrWant: peer,
		},
		{
			description:    "zoned link-local addresses are rejected",
			headers:        map[string][]string{"X-Forwarded-For": {"fe80::1%eth0"}},
			remoteAddrWant: peer,
		},
		{
			description:    "zoned real-IP values are rejected",
			headers:        map[string][]string{"X-Real-Ip": {"fe80::1%x - - [01/Jan/2026]"}},
			remoteAddrWant: peer,
		},
		{
			description:    "zoned IPv4-mapped addresses are rejected",
			headers:        map[string][]string{"X-Forwarded-For": {"::ffff:198.51.100.1%x"}},
			remoteAddrWant: peer,
		},
		{
			description:    "configured header takes precedence over forwarded-for",
			clientIPHeader: "X-Real-IP",
			headers: map[string][]string{
				"X-Forwarded-For": {"203.0.113.66"},
				"X-Real-Ip":       {"198.51.100.2"},
			},
			remoteAddrWant: "198.51.100.2:0",
		},
		{
			description:    "configured header that is missing keeps the peer instead of falling back",
			clientIPHeader: "CF-Connecting-IP",
			headers:        map[string][]string{"X-Forwarded-For": {"203.0.113.66"}},
			remoteAddrWant: peer,
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = peer
			for k, values := range tt.headers {
				for _, v := range values {
					r.Header.Add(k, v)
				}
			}
			r.Header.Set("X-Forwarded-Host", "untrusted.example")
			r.Header.Set("X-Forwarded-Proto", "https")

			h := ProxyIPHeadersHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got, want := r.RemoteAddr, tt.remoteAddrWant; got != want {
					t.Errorf("RemoteAddr=%q, want=%q", got, want)
				}
				if got, want := r.Host, "example.com"; got != want {
					t.Errorf("Host=%q, want=%q", got, want)
				}
				if got, want := r.URL.Scheme, ""; got != want {
					t.Errorf("scheme=%q, want=%q", got, want)
				}
				w.WriteHeader(http.StatusNoContent)
			}), tt.clientIPHeader)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if got, want := w.Code, http.StatusNoContent; got != want {
				t.Fatalf("status=%d, want=%d", got, want)
			}
		})
	}
}

func TestBehindProxy(t *testing.T) {
	for value, want := range map[string]bool{
		"":      false,
		"0":     false,
		"false": false,
		"False": false,
		"no":    false,
		"n":     false,
		"off":   false,
		" off ": false,
		"y":     true,
		"yes":   true,
		"1":     true,
		"true":  true,
	} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("LP_BEHIND_PROXY", value)
			if got := BehindProxy(); got != want {
				t.Errorf("BehindProxy()=%v, want=%v", got, want)
			}
		})
	}
}

func TestProxyThatReportsNoAddressesIsNoticed(t *testing.T) {
	for _, tt := range []struct {
		description    string
		clientIPHeader string
		header         string
		value          string
		warningWant    string
	}{
		{description: "X-Forwarded-For", header: "X-Forwarded-For", value: "192.0.2.7"},
		{description: "X-Real-IP", header: "X-Real-IP", value: "192.0.2.7"},
		{description: "configured header", clientIPHeader: "CF-Connecting-IP", header: "CF-Connecting-IP", value: "2001:db8::7"},
		{description: "no header", header: "User-Agent", value: "dummy", warningWant: "in the header X-Forwarded-For or X-Real-IP."},
		{description: "header without an address", header: "X-Forwarded-For", value: "SECRET\nunknown", warningWant: "in the header X-Forwarded-For or X-Real-IP."},
		{description: "another header than the configured one", clientIPHeader: "X-Real-IP", header: "X-Forwarded-For", value: "192.0.2.7", warningWant: "in the header X-Real-IP."},
	} {
		t.Run(tt.description, func(t *testing.T) {
			var out bytes.Buffer
			defer log.SetOutput(log.Writer())
			log.SetOutput(&out)

			served := 0
			h := ProxyIPHeadersHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				served++
			}), tt.clientIPHeader)
			for range 3 {
				r := httptest.NewRequest(http.MethodGet, "/", nil)
				r.Header.Set(tt.header, tt.value)
				h.ServeHTTP(httptest.NewRecorder(), r)
			}

			if got, want := served, 3; got != want {
				t.Errorf("served %d requests, want %d", got, want)
			}
			warnings := 0
			if tt.warningWant != "" {
				warnings = 1
			}
			if got, want := strings.Count(out.String(), "WARNING"), warnings; got != want {
				t.Errorf("logged %d warnings, want %d: %s", got, want, out.String())
			}
			if !strings.Contains(out.String(), tt.warningWant) {
				t.Errorf("log=%q, want it to contain %q", out.String(), tt.warningWant)
			}
			if strings.Contains(out.String(), "SECRET") {
				t.Error("the warning repeats what the client sent")
			}
		})
	}
}

func TestWarnAboutProxy(t *testing.T) {
	for _, tt := range []struct {
		description  string
		header       string
		warningsWant int
	}{
		{description: "direct requests", header: "User-Agent", warningsWant: 0},
		{description: "proxy with X-Forwarded-For", header: "X-Forwarded-For", warningsWant: 1},
		{description: "proxy with X-Real-IP", header: "X-Real-IP", warningsWant: 1},
	} {
		t.Run(tt.description, func(t *testing.T) {
			var out bytes.Buffer
			previous := log.Writer()
			log.SetOutput(&out)
			defer log.SetOutput(previous)

			served := 0
			h := WarnAboutProxy(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				served++
			}))
			for range 3 {
				r := httptest.NewRequest(http.MethodGet, "/", nil)
				r.Header.Set(tt.header, "192.0.2.7")
				h.ServeHTTP(httptest.NewRecorder(), r)
			}

			if got, want := served, 3; got != want {
				t.Errorf("served %d requests, want %d", got, want)
			}
			if got, want := strings.Count(out.String(), "WARNING"), tt.warningsWant; got != want {
				t.Errorf("logged %d warnings, want %d: %s", got, want, out.String())
			}
		})
	}
}

func TestProxiedClientsAreRateLimitedByRealIP(t *testing.T) {
	limiter := limit.New(1)
	h := ProxyIPHeadersHandler(limiter.Limit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})), "")

	for _, tt := range []struct {
		description  string
		forwardedFor string
		statusWant   int
	}{
		{
			description:  "first upload from 198.51.100.1 is allowed",
			forwardedFor: "203.0.113.7, 198.51.100.1",
			statusWant:   http.StatusNoContent,
		},
		{
			description:  "rotating the spoofed address does not reset the limit",
			forwardedFor: "203.0.113.8, 198.51.100.1",
			statusWant:   http.StatusTooManyRequests,
		},
		{
			description:  "spoofing an address with a port does not bypass the limit",
			forwardedFor: "203.0.113.9:1, 198.51.100.1",
			statusWant:   http.StatusTooManyRequests,
		},
		{
			description:  "a different client has its own limit",
			forwardedFor: "198.51.100.2",
			statusWant:   http.StatusNoContent,
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPut, "/", nil)
			r.RemoteAddr = "10.0.0.2:44321"
			r.Header.Set("X-Forwarded-For", tt.forwardedFor)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if got, want := w.Code, tt.statusWant; got != want {
				t.Fatalf("status=%d, want=%d", got, want)
			}
		})
	}
}
