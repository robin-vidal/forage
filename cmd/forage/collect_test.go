package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"forage/internal/extract"
	"forage/internal/freshrss"
	"forage/internal/store"
)

func fakeServer(t *testing.T, failStream bool) *httptest.Server {
	t.Helper()
	long := strings.Repeat("<p>"+strings.Repeat("word ", 50)+"end.</p>", 8)

	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("POST /api/greader.php/accounts/ClientLogin", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "Auth=token")
	})
	mux.HandleFunc("GET /api/greader.php/reader/api/0/tag/list", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tags":[{"id":"user/-/label/Tech"},{"id":"user/-/label/News"}]}`)
	})
	mux.HandleFunc("GET /api/greader.php/reader/api/0/stream/contents/reading-list", func(w http.ResponseWriter, r *http.Request) {
		if failStream {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		item := func(id, label, summary, href string) map[string]any {
			return map[string]any{
				"id":         id,
				"title":      "Title " + id,
				"published":  1764316700,
				"categories": []string{"user/-/state/com.google/reading-list", "user/-/label/" + label},
				"alternate":  []map[string]string{{"href": href}},
				"origin":     map[string]string{"title": "Site"},
				"summary":    map[string]string{"content": summary},
			}
		}
		page := map[string]any{}
		if r.URL.Query().Get("c") == "" {
			page["items"] = []any{
				item("a", "Tech", long, srv.URL+"/unused"),
				item("b", "Tech", "<p>short</p>", srv.URL+"/article"),
			}
			page["continuation"] = "next"
		} else {
			page["items"] = []any{
				item("c", "News", "<p>short</p>", srv.URL+"/missing"),
				item("a", "Tech", long, srv.URL+"/unused"),
			}
		}
		json.NewEncoder(w).Encode(page)
	})
	mux.HandleFunc("GET /article", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html><body><article>"+long+"</article></body></html>")
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func newTestCollector(t *testing.T, srv *httptest.Server, st *store.Store, now time.Time) *collector {
	return &collector{
		store:     st,
		client:    freshrss.New(srv.URL, "alice", "secret", srv.Client()),
		extractor: extract.New(srv.Client()),
		log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		now:       func() time.Time { return now },
	}
}

func TestCollectTwiceInsertsNoDuplicates(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := fakeServer(t, false)
	now := time.Unix(1764320000, 0)

	stats, err := newTestCollector(t, srv, st, now).run(ctx)
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	want := collectStats{Fetched: 4, Skipped: 1, Extracted: 1, ExtractFailed: 1, Inserted: 3}
	if stats != want {
		t.Errorf("first run stats = %+v, want %+v", stats, want)
	}

	last, ok, err := st.LastCollectAt(ctx)
	if err != nil || !ok || !last.Equal(now) {
		t.Fatalf("last_collect_at = %v ok=%v err=%v", last, ok, err)
	}

	stats, err = newTestCollector(t, srv, st, now.Add(time.Hour)).run(ctx)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if stats.Inserted != 0 || stats.Skipped != 4 {
		t.Errorf("second run stats = %+v, want 0 inserted and 4 skipped", stats)
	}
}

func TestCollectFailureKeepsLastCollectAt(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, err := newTestCollector(t, fakeServer(t, true), st, time.Now()).run(ctx); err == nil {
		t.Fatal("expected error")
	}
	if _, ok, err := st.LastCollectAt(ctx); err != nil || ok {
		t.Fatalf("last_collect_at set after failure: ok=%v err=%v", ok, err)
	}
}
