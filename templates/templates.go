package templates

import (
	"embed"
	"html/template"
	"log"
)

//go:embed ingest.html
var ingestFS embed.FS

var IngestTemplate = mustParseTemplate("ingest.html")

func mustParseTemplate(name string) *template.Template {
	t, err := template.ParseFS(ingestFS, name)
	if err != nil {
		log.Fatalf("failed to parse template %s: %v", name, err)
	}
	return t
}


