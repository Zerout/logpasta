package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serveHomepage(t *testing.T, sp SiteProperties, method string) *httptest.ResponseRecorder {
	t.Helper()
	s := defaultServer{
		router:    http.NewServeMux(),
		siteProps: sp,
	}
	s.routes()
	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, httptest.NewRequest(method, "/", nil))
	return w
}

func TestHomepageEscapesTitleAndSubtitle(t *testing.T) {
	w := serveHomepage(t, SiteProperties{
		Title:      `My <b>"Cool"</b> & Co`,
		Subtitle:   `<script>alert(1)</script>`,
		FooterHTML: `<p class="notice">Only <em>cool</em> users</p>`,
	}, http.MethodGet)

	if got, want := w.Code, http.StatusOK; got != want {
		t.Fatalf("status=%d, want=%d", got, want)
	}
	body := w.Body.String()
	for _, raw := range []string{`<b>"Cool"</b>`, `<script>alert(1)</script>`} {
		if strings.Contains(body, raw) {
			t.Errorf("homepage contains unescaped %q", raw)
		}
	}
	for _, escaped := range []string{
		`<title>My &lt;b&gt;&#34;Cool&#34;&lt;/b&gt; &amp; Co</title>`,
		`&lt;script&gt;alert(1)&lt;/script&gt;`,
	} {
		if !strings.Contains(body, escaped) {
			t.Errorf("homepage is missing escaped text %q", escaped)
		}
	}
	if !strings.Contains(body, `<p class="notice">Only <em>cool</em> users</p>`) {
		t.Errorf("custom footer HTML was not rendered as HTML")
	}
}

func TestHomepageRendersDefaultsUnchanged(t *testing.T) {
	w := serveHomepage(t, SiteProperties{
		Title:    "LogPasta",
		Subtitle: "A minimalist, open-source debug log upload service",
		ShowDocs: true,
	}, http.MethodGet)

	body := w.Body.String()
	for _, want := range []string{
		"<title>LogPasta</title>",
		"<h1>LogPasta</h1>",
		`<p class="subtitle">A minimalist, open-source debug log upload service</p>`,
		"LogPasta's source is available",
		`<script src="/static/third-party/prism/prism.js" data-manual></script>`,
		`<script src="/static/js/app.js"></script>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("homepage is missing %q", want)
		}
	}
	if strings.Contains(body, `class="footer"`) {
		t.Errorf("homepage renders an empty footer")
	}
}

func TestHomepageRestrictsWhatTheBrowserMayLoad(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		t.Run(method, func(t *testing.T) {
			w := serveHomepage(t, SiteProperties{Title: "LogPasta", ShowDocs: true}, method)
			csp := w.Header().Get("Content-Security-Policy")
			for _, directive := range []string{
				"default-src 'self'",
				"script-src 'self'",
				"style-src 'self'",
				"object-src 'none'",
				"base-uri 'none'",
				"frame-ancestors 'none'",
			} {
				if !strings.Contains(csp, directive) {
					t.Errorf("Content-Security-Policy=%q, missing %q", csp, directive)
				}
			}
			if got, want := w.Header().Get("X-Frame-Options"), "DENY"; got != want {
				t.Errorf("X-Frame-Options=%q, want=%q", got, want)
			}
		})
	}
}

func TestHomepageRendersFromAnyWorkingDirectory(t *testing.T) {
	// The template is embedded, so the release binaries work without the
	// source tree next to them.
	t.Chdir(t.TempDir())
	w := serveHomepage(t, SiteProperties{Title: "LogPasta"}, http.MethodGet)
	if got, want := w.Code, http.StatusOK; got != want {
		t.Fatalf("status=%d, want=%d", got, want)
	}
	if !strings.Contains(w.Body.String(), "<title>LogPasta</title>") {
		t.Errorf("homepage is missing its title")
	}
}
