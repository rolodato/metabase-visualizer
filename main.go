package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"time"

	_ "github.com/marcboeker/go-duckdb/v2"
	"github.com/rolodato/metabase-visualizer/ddl"
	"github.com/rolodato/metabase-visualizer/templates"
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

	// GET /ingest renders a barebones HTML form; POST /ingest processes the form
	mux.HandleFunc("/ingest", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			if err := templates.IngestTemplate.Execute(w, nil); err != nil {
				log.Printf("failed to render ingest template: %v", err)
				http.Error(w, "failed to render page", http.StatusInternalServerError)
				return
			}
		case http.MethodPost:
			if err := r.ParseForm(); err != nil {
				http.Error(w, "invalid form submission", http.StatusBadRequest)
				return
			}
			apiKey := r.FormValue("api_key")
			metabaseURLStr := r.FormValue("metabase_url")
			if apiKey == "" || metabaseURLStr == "" {
				http.Error(w, "api_key and metabase_url are required", http.StatusBadRequest)
				return
			}
			parsedURL, err := url.Parse(metabaseURLStr)
			if err != nil || parsedURL.Host == "" || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") {
				http.Error(w, "metabase_url must be a valid http(s) URL", http.StatusBadRequest)
				return
			}

			if err := ingestFromMetabase(r.Context(), db, apiKey, parsedURL); err != nil {
				log.Printf("ingestion failed: %v", err)
				http.Error(w, "ingestion failed", http.StatusInternalServerError)
				return
			}

			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte("ingestion started"))
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	log.Println("listening on http://localhost:3333")
	log.Fatal(http.ListenAndServe(":3333", mux))
}

type metabaseTasksResponse struct {
	Total  int                 `json:"total"`
	Limit  int                 `json:"limit"`
	Offset int                 `json:"offset"`
	Data   []metabaseTaskEntry `json:"data"`
}

type metabaseTaskEntry struct {
	ID          int             `json:"id"`
	Task        string          `json:"task"`
	DBID        *int            `json:"db_id"`
	StartedAt   time.Time       `json:"started_at"`
	EndedAt     *time.Time      `json:"ended_at"`
	Duration    *int            `json:"duration"`
	TaskDetails json.RawMessage `json:"task_details"`
	Status      string          `json:"status"`
}

// ingestFromMetabase calls the Metabase /api/task endpoint and inserts results into DuckDB.
func ingestFromMetabase(ctx context.Context, db *sql.DB, apiKey string, baseURL *url.URL) error {
	client := &http.Client{Timeout: 5 * time.Second}
	const pageLimit = 500

	for offset := 0; ; offset += pageLimit {
		fmt.Printf("ingesting from metabase at offset %d\n", offset)
		q := url.Values{}
		q.Set("limit", strconv.Itoa(pageLimit))
		q.Set("offset", strconv.Itoa(offset))
		q.Set("sort_column", "started_at")
		q.Set("sort_direction", "desc")
		tasksURL := baseURL.ResolveReference(&url.URL{Path: "/api/task", RawQuery: q.Encode()})

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, tasksURL.String(), nil)
		if err != nil {
			return err
		}
		req.Header.Set("accept", "application/json")
		req.Header.Set("x-api-key", apiKey)

		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("metabase api returned status %d", resp.StatusCode)
		}

		var payload metabaseTasksResponse
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			return err
		}

		if len(payload.Data) == 0 {
			break
		}

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		stmt, err := tx.PrepareContext(ctx, "INSERT INTO task (id, task, details, started_at, ended_at, duration) VALUES (?, ?, CAST(? AS JSON), ?, ?, ?) ON CONFLICT (id) DO NOTHING")
		if err != nil {
			_ = tx.Rollback()
			return err
		}

		pageInserted := int64(0)
		for _, t := range payload.Data {
			var details interface{}
			if len(t.TaskDetails) > 0 && string(t.TaskDetails) != "null" {
				details = string(t.TaskDetails)
			} else {
				details = nil
			}

			var endedAt interface{}
			if t.EndedAt != nil {
				endedAt = *t.EndedAt
			} else {
				endedAt = nil
			}

			var duration interface{}
			if t.Duration != nil {
				duration = *t.Duration
			} else {
				duration = nil
			}

			idStr := strconv.Itoa(t.ID)
			res, err := stmt.ExecContext(ctx, idStr, t.Task, details, t.StartedAt, endedAt, duration)
			if err != nil {
				stmt.Close()
				_ = tx.Rollback()
				return err
			}
			affected, _ := res.RowsAffected()
			pageInserted += affected
		}

		if err := stmt.Close(); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}

		// If this page had no new inserts, we've reached the already-ingested frontier.
		if pageInserted == 0 {
			break
		}

		// If we've paginated past the reported total, stop.
		if payload.Offset+len(payload.Data) >= payload.Total {
			break
		}
	}
	return nil
}
