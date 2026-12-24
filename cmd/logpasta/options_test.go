package main

import (
	"bytes"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mattn/go-sqlite3"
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
			want:           []string{"upload limit is -5"},
		},
		{
			description: "zero paste size",
			maxPasteMiB: 0,
			want:        []string{"paste size is 0 MiB"},
		},
		{
			description: "negative paste size",
			maxPasteMiB: -1,
			want:        []string{"paste size is -1 MiB"},
		},
		{
			description: "paste size that overflows when converted to bytes",
			maxPasteMiB: 99999999999999,
			want:        []string{"paste size is 99999999999999 MiB"},
		},
		{
			description: "largest paste size that the database can store",
			maxPasteMiB: 953,
		},
		{
			description: "paste size that the database can't store",
			maxPasteMiB: 954,
			want:        []string{"the database can't store pastes of more than 953 MiB"},
		},
		{
			description:    "several mistakes",
			ignored:        []string{"typo"},
			perMinuteLimit: -1,
			maxPasteMiB:    -1,
			want:           []string{`"typo"`, "upload limit is -1", "paste size is -1 MiB"},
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

func TestMaxStorableSizeIsWhatSQLiteAllows(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	var maxRowSize int
	if err := conn.Raw(func(c any) error {
		maxRowSize = c.(*sqlite3.SQLiteConn).GetLimit(sqlite3.SQLITE_LIMIT_LENGTH)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if got, want := maxStorableMiB, maxRowSize/bytesPerMiB; got != want {
		t.Errorf("maxStorableMiB=%d, but SQLite stores up to %d MiB", got, want)
	}
}

func TestHandlerUsesTheRightClientIP(t *testing.T) {
	const (
		connection = "192.0.2.1" // httptest's default.
		header     = "198.51.100.7"
	)
	for _, tt := range []struct {
		description string
		behindProxy bool
		clientIP    string
		warningWant bool
	}{
		{description: "without a proxy", behindProxy: false, clientIP: connection, warningWant: true},
		{description: "behind a proxy", behindProxy: true, clientIP: header, warningWant: false},
	} {
		t.Run(tt.description, func(t *testing.T) {
			var accessLog, errorLog bytes.Buffer
			previous := log.Writer()
			log.SetOutput(&errorLog)
			defer log.SetOutput(previous)

			h := newHandler(&accessLog, http.NotFoundHandler(), tt.behindProxy, "")
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Header.Set("X-Forwarded-For", header)
			h.ServeHTTP(httptest.NewRecorder(), r)

			if got := accessLog.String(); !strings.HasPrefix(got, tt.clientIP+" ") {
				t.Errorf("access log %q does not start with %s", got, tt.clientIP)
			}
			if got := strings.Contains(errorLog.String(), "WARNING"); got != tt.warningWant {
				t.Errorf("warned about a proxy: %v, want %v", got, tt.warningWant)
			}
		})
	}
}

func TestProxyWarnings(t *testing.T) {
	for _, tt := range []struct {
		variable       string
		behindProxy    bool
		clientIPHeader string
		want           string
	}{
		{variable: "", behindProxy: false},
		{variable: "no", behindProxy: false},
		{variable: "y", behindProxy: true, clientIPHeader: "X-Real-IP"},
		{variable: " TRUE ", behindProxy: true},
		{variable: "flase", behindProxy: true, want: `LP_BEHIND_PROXY is "flase"`},
		{variable: "n", behindProxy: false, clientIPHeader: "X-Real-IP", want: "ignoring LP_CLIENT_IP_HEADER"},
	} {
		t.Run(fmt.Sprintf("%q with header %q", tt.variable, tt.clientIPHeader), func(t *testing.T) {
			got := strings.Join(proxyWarnings(tt.variable, tt.behindProxy, tt.clientIPHeader), "\n")
			if (tt.want == "") != (got == "") || !strings.Contains(got, tt.want) {
				t.Errorf("warnings=%q, want=%q", got, tt.want)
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
		baseURL        string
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
		{
			description: "address for links",
			baseURL:     "https://paste.example.com",
			want:        "Settings: pastes up to 2 MiB, no upload limit, not behind a proxy, links start with https://paste.example.com",
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			if got := settingsSummary(tt.perMinuteLimit, 2, tt.behindProxy, tt.clientIPHeader, tt.baseURL); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}
