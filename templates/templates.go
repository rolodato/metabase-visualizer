package templates

import (
	"embed"
	"html/template"
	"log"
)

//go:embed *.html
var templateFS embed.FS

var IngestTemplate = mustParseTemplate("ingest.html")
var IndexTemplate = mustParseTemplate("index.html")

func mustParseTemplate(name string) *template.Template {
	t, err := template.ParseFS(templateFS, name)
	if err != nil {
		log.Fatalf("failed to parse template %s: %v", name, err)
	}
	return t
}


