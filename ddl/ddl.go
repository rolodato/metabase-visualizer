package ddl

import (
	"database/sql"
	_ "embed"
)

//go:embed ddl.sql
var schemaSQL string

func CreateSchema(db *sql.DB) error {
	_, err := db.Exec(schemaSQL)
	return err
}
