package handlers

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"regexp"

	gorilla "github.com/mtlynch/gorilla-handlers"
)

// pasteLink matches the path of a link to a paste. IDs have 16 characters, or 8
// in earlier versions. The path may continue after the ID, because a period that
// someone copied along with a link doesn't make it any less secret.
var pasteLink = regexp.MustCompile(`^/([0-9A-Za-z]{16}|[0-9A-Za-z]{8})(?:[^0-9A-Za-z]|$)`)

// AccessLogHandler logs every request to out in Apache Common Log Format, with
// two differences from the library's own handler for that format:
//
// The username is always "-". LogPasta has no logins, and the library copies
// the name from the request unescaped, so clients could write fake log lines.
//
// Links to pastes are shortened, because anyone who knows one can read the
// paste.
func AccessLogHandler(out io.Writer, next http.Handler) http.Handler {
	return gorilla.CustomLoggingHandler(out, next, writeAccessLogLine)
}

func writeAccessLogLine(out io.Writer, p gorilla.LogFormatterParams) {
	clientIP, _, err := net.SplitHostPort(p.Request.RemoteAddr)
	if err != nil {
		clientIP = p.Request.RemoteAddr
	}

	uri := p.Request.RequestURI
	if match := pasteLink.FindStringSubmatch(p.URL.Path); match != nil {
		id := match[1]
		uri = "/" + shortenEntryId(id) + p.URL.Path[len("/")+len(id):]
	}

	// %q escapes line breaks and other control characters.
	if _, err := fmt.Fprintf(out, "%s - - [%s] %q %d %d\n",
		clientIP,
		p.TimeStamp.Format("02/Jan/2006:15:04:05 -0700"),
		fmt.Sprintf("%s %s %s", p.Request.Method, uri, p.Request.Proto),
		p.StatusCode,
		p.Size); err != nil {
		log.Printf("failed to write access log: %v", err)
	}
}

// shortenEntryId returns enough of a paste's ID to recognize it in the log, but
// too little to find the paste.
func shortenEntryId(id string) string {
	return id[:len(id)/4] + "***"
}
