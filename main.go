package main

import (
	"database/sql"
	"log"

	_ "github.com/marcboeker/go-duckdb/v2"
	"github.com/rolodato/metabase-visualizer/ddl"
)

func main() {
	db, err := sql.Open("duckdb", "db.db")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	err = ddl.CreateSchema(db)
	if err != nil {
		log.Fatal(err)
	}
	log.Println("DuckDB schema created")
}
