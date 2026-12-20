package handlers

import (
	"html/template"
	"log"
	"net/http"
	"path"
)

const indexFilename = "index.html"
const viewsRootDir = "./views"

// homepageContentSecurityPolicy lets the homepage load only its own scripts,
// styles and images and talk only to this server, so injected markup could
// neither run scripts nor load anything, and other sites can't frame it.
const homepageContentSecurityPolicy = "default-src 'self'; script-src 'self'; " +
	"style-src 'self'; img-src 'self' data:; connect-src 'self'; " +
	"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

type indexView struct {
	Title      string
	Subtitle   string
	FooterHTML template.HTML
	ShowDocs   bool
}

func (s defaultServer) serveIndexPage() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		indexTemplate, err := template.New(indexFilename).
			ParseFiles(path.Join(viewsRootDir, indexFilename))
		if err != nil {
			log.Printf("failed to load homepage template: %v", err)
			http.Error(w, "failed to load page", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Security-Policy", homepageContentSecurityPolicy)
		w.Header().Set("X-Frame-Options", "DENY")
		if err := indexTemplate.ExecuteTemplate(w, indexFilename, indexView{
			Title:    s.siteProps.Title,
			Subtitle: s.siteProps.Subtitle,
			// The -footer flag is HTML by design, and only the operator sets it.
			FooterHTML: template.HTML(s.siteProps.FooterHTML), // #nosec G203
			ShowDocs:   s.siteProps.ShowDocs,
		}); err != nil {
			log.Printf("failed to render homepage: %v", err)
			http.Error(w, "failed to render page", http.StatusInternalServerError)
		}
	}
}
