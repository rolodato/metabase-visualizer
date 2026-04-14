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
    // "sort"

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
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		var count int
		if err := db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM task").Scan(&count); err != nil {
			log.Printf("failed to count tasks: %v", err)
		}
		if count == 0 {
			if err := templates.IngestTemplate.Execute(w, nil); err != nil {
				log.Printf("failed to render ingest template: %v", err)
				http.Error(w, "failed to render page", http.StatusInternalServerError)
			}
			return
		}
		if err := templates.IndexTemplate.Execute(w, nil); err != nil {
			log.Printf("failed to render index template: %v", err)
			http.Error(w, "failed to render page", http.StatusInternalServerError)
			return
		}
	})

	mux.HandleFunc("/api/timeline", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		limit := 500
		offset := 0
		if v := r.URL.Query().Get("limit"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 5000 {
				limit = n
			}
		}
		if v := r.URL.Query().Get("offset"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				offset = n
			}
		}

		// Optional time window filtering [start, end] (RFC3339). If provided, return tasks overlapping the window.
		var (
			filterStart time.Time
			filterEnd   time.Time
			haveStart   bool
			haveEnd     bool
		)
		if v := r.URL.Query().Get("start"); v != "" {
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				filterStart = t
				haveStart = true
			}
		}
		if v := r.URL.Query().Get("end"); v != "" {
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				filterEnd = t
				haveEnd = true
			}
		}

		var total int
		if haveStart && haveEnd {
			// Count tasks overlapping the window: started_at <= end AND (ended_at IS NULL OR ended_at >= start)
			if err := db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM task WHERE started_at <= ? AND (ended_at IS NULL OR ended_at >= ?)", filterEnd, filterStart).Scan(&total); err != nil {
				log.Printf("timeline count failed: %v", err)
				http.Error(w, `{"error":"count failed"}`, http.StatusInternalServerError)
				return
			}
		} else {
			if err := db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM task").Scan(&total); err != nil {
				log.Printf("timeline count failed: %v", err)
				http.Error(w, `{"error":"count failed"}`, http.StatusInternalServerError)
				return
			}
		}

		var rows *sql.Rows
		var err error
		if haveStart && haveEnd {
			rows, err = db.QueryContext(r.Context(), "SELECT id, task, started_at, ended_at, status FROM task WHERE started_at <= ? AND (ended_at IS NULL OR ended_at >= ?) ORDER BY started_at DESC LIMIT ? OFFSET ?", filterEnd, filterStart, limit, offset)
		} else {
			rows, err = db.QueryContext(r.Context(), "SELECT id, task, started_at, ended_at, status FROM task ORDER BY started_at DESC LIMIT ? OFFSET ?", limit, offset)
		}
		if err != nil {
			log.Printf("timeline query failed: %v", err)
			http.Error(w, `{"error":"query failed"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type timelineGroup struct {
			ID      string `json:"id"`
			Content string `json:"content"`
		}
		type timelineItem struct {
			ID        string     `json:"id"`
			Group     string     `json:"group"`
			Start     time.Time  `json:"start"`
			End       *time.Time `json:"end,omitempty"`
			Content   string     `json:"content"`
			Status    string     `json:"status"`
			ClassName string     `json:"className,omitempty"`
		}
		type timelineResponse struct {
			Total  int             `json:"total"`
			Limit  int             `json:"limit"`
			Offset int             `json:"offset"`
			Groups []timelineGroup `json:"groups"`
			Items  []timelineItem  `json:"items"`
		}

		groupsMap := map[string]timelineGroup{}
		var items []timelineItem

		for rows.Next() {
			var (
				id    string
				task  string
				started time.Time
				ended   sql.NullTime
				status string
			)
			if err := rows.Scan(&id, &task, &started, &ended, &status); err != nil {
				log.Printf("timeline scan failed: %v", err)
				http.Error(w, `{"error":"scan failed"}`, http.StatusInternalServerError)
				return
			}
			if _, ok := groupsMap[task]; !ok {
				groupsMap[task] = timelineGroup{ID: task, Content: task}
			}
			var endPtr *time.Time
			if ended.Valid {
				endPtr = &ended.Time
			}
			items = append(items, timelineItem{
				ID: id,
				Group: task,
				Start: started,
				End: endPtr,
				Content: "",
				Status: status,
				ClassName: "item-" + status,
			})
		}
		if err := rows.Err(); err != nil {
			log.Printf("timeline rows err: %v", err)
			http.Error(w, `{"error":"rows failed"}`, http.StatusInternalServerError)
			return
		}

		groups := make([]timelineGroup, 0, len(groupsMap))
		for _, g := range groupsMap {
			groups = append(groups, g)
		}
		// sort.Slice(groups, func(i, j int) bool { return groups[i].Content < groups[j].Content })

		resp := timelineResponse{Total: total, Limit: limit, Offset: offset, Groups: groups, Items: items}
		_ = json.NewEncoder(w).Encode(resp)
	})

	mux.HandleFunc("/api/task", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		id := r.URL.Query().Get("id")
		if id == "" {
			http.Error(w, `{"error":"missing id"}`, http.StatusBadRequest)
			return
		}
		row := db.QueryRowContext(r.Context(), "SELECT id, task, started_at, ended_at, duration, status, details FROM task WHERE id = ?", id)
		var (
			resID string
			task string
			started time.Time
			ended sql.NullTime
			duration sql.NullInt64
			status string
			details interface{}
		)
		if err := row.Scan(&resID, &task, &started, &ended, &duration, &status, &details); err != nil {
			if err == sql.ErrNoRows {
				http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
				return
			}
			log.Printf("task fetch failed: %v", err)
			http.Error(w, `{"error":"query failed"}`, http.StatusInternalServerError)
			return
		}
		type taskResponse struct {
			ID string `json:"id"`
			Task string `json:"task"`
			StartedAt time.Time `json:"started_at"`
			EndedAt *time.Time `json:"ended_at,omitempty"`
			Duration *int64 `json:"duration,omitempty"`
			Status string `json:"status"`
			Details json.RawMessage `json:"details,omitempty"`
		}
		var endPtr *time.Time
		if ended.Valid { endPtr = &ended.Time }
		var durPtr *int64
		if duration.Valid { v := duration.Int64; durPtr = &v }
		var raw json.RawMessage
		switch v := details.(type) {
		case nil:
			// no-op
		case string:
			if v != "" { raw = json.RawMessage(v) }
		case []byte:
			if len(v) > 0 { raw = json.RawMessage(v) }
		default:
			if b, err := json.Marshal(v); err == nil { raw = json.RawMessage(b) }
		}
		_ = json.NewEncoder(w).Encode(taskResponse{
			ID: resID,
			Task: task,
			StartedAt: started,
			EndedAt: endPtr,
			Duration: durPtr,
			Status: status,
			Details: raw,
		})
	})

	mux.HandleFunc("/api/settings", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		rows, err := db.QueryContext(r.Context(), "SELECT key, value FROM setting")
		if err != nil {
			http.Error(w, `{"error":"query failed"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()
		settings := map[string]string{}
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err != nil {
				continue
			}
			settings[k] = v
		}
		_ = json.NewEncoder(w).Encode(settings)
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

			metabaseBase := parsedURL.Scheme + "://" + parsedURL.Host
			if _, err := db.ExecContext(r.Context(), "INSERT INTO setting (key, value) VALUES ('metabase_url', ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", metabaseBase); err != nil {
				log.Printf("failed to save metabase_url setting: %v", err)
			}

			if err := ingestFromMetabase(r.Context(), db, apiKey, parsedURL); err != nil {
				log.Printf("ingestion failed: %v", err)
				http.Error(w, "ingestion failed", http.StatusInternalServerError)
				return
			}

			http.Redirect(w, r, "/", http.StatusSeeOther)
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
		stmt, err := tx.PrepareContext(ctx, "INSERT INTO task (id, task, details, started_at, ended_at, duration, status) VALUES (?, ?, CAST(? AS JSON), ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING")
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
			res, err := stmt.ExecContext(ctx, idStr, t.Task, details, t.StartedAt, endedAt, duration, t.Status)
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
