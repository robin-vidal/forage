package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestInsertArticleIsIdempotent(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	a := Article{ID: "tag:1", URL: "https://example.com/a", Title: "A", PublishedAt: time.Unix(100, 0)}

	inserted, err := s.InsertArticle(ctx, a)
	if err != nil || !inserted {
		t.Fatalf("first insert: inserted=%v err=%v", inserted, err)
	}
	inserted, err = s.InsertArticle(ctx, a)
	if err != nil || inserted {
		t.Fatalf("second insert: inserted=%v err=%v", inserted, err)
	}

	exists, err := s.Exists(ctx, a.ID)
	if err != nil || !exists {
		t.Fatalf("Exists: %v %v", exists, err)
	}
	exists, err = s.Exists(ctx, "tag:missing")
	if err != nil || exists {
		t.Fatalf("Exists missing: %v %v", exists, err)
	}
}

func TestLastCollectAt(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)

	if _, ok, err := s.LastCollectAt(ctx); err != nil || ok {
		t.Fatalf("empty store: ok=%v err=%v", ok, err)
	}

	for _, ts := range []int64{1000, 2000} {
		if err := s.SetLastCollectAt(ctx, time.Unix(ts, 0)); err != nil {
			t.Fatal(err)
		}
		got, ok, err := s.LastCollectAt(ctx)
		if err != nil || !ok || got.Unix() != ts {
			t.Fatalf("got %v ok=%v err=%v, want %d", got, ok, err, ts)
		}
	}
}

func TestReopenKeepsSchema(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	for range 2 {
		s, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		s.Close()
	}
}
