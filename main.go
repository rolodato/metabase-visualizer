package main

import (
	"database/sql"
	"log"
	"net/http"

	_ "github.com/marcboeker/go-duckdb/v2"
	"github.com/rolodato/metabase-visualizer/ddl"
)

func main() {
	db, err := sql.Open("duckdb", "db.db")
	if err != nil {
		log.Fatalf("failed to open DuckDB database at db.db: %v", err)
	}
	defer db.Close()

	err = ddl.CreateSchema(db)
	if err != nil {
		log.Fatalf("failed to create schema: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {

	})
	log.Println("listening on http://localhost:3333")
	log.Fatal(http.ListenAndServe(":3333", mux))
}
