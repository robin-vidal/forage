package freshrss

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) *os.File {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestParseAuth(t *testing.T) {
	token, err := parseAuth(fixture(t, "clientlogin.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "alice/8e6845e089457af25303abc6f53356eb60bdb5f8"; token != want {
		t.Errorf("token = %q, want %q", token, want)
	}

	if _, err := parseAuth(strings.NewReader("Error=BadAuthentication\n")); err == nil {
		t.Error("expected error when Auth line is missing")
	}
}

func TestParseTagList(t *testing.T) {
	names, err := parseTagList(fixture(t, "tag_list.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Tech", "Science & Nature", "rust"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("names = %q, want %q", names, want)
	}
}

func TestParseStream(t *testing.T) {
	items, cont, err := parseStream(fixture(t, "stream_page1.json"))
	if err != nil {
		t.Fatal(err)
	}
	if cont != "1764316600000000" {
		t.Errorf("continuation = %q", cont)
	}
	want := []Item{
		{
			ID:          "tag:google.com,2005:reader/item/0006441d1a4c1f7a",
			Title:       "Go 1.27 released",
			URL:         "https://go.dev/blog/go1.27",
			Published:   time.Unix(1764316700, 0),
			Category:    "Tech",
			Source:      "The Go Blog",
			SummaryHTML: "<p>The Go team is <b>happy</b> to announce Go 1.27.</p>",
		},
		{
			ID:        "tag:google.com,2005:reader/item/0006441d1a4c1f7b",
			Title:     "No alternate, no label",
			Published: time.Unix(1764316600, 0),
			Source:    "Misc",
		},
	}
	if !reflect.DeepEqual(items, want) {
		t.Errorf("items =\n%+v\nwant\n%+v", items, want)
	}

	_, cont, err = parseStream(fixture(t, "stream_page2.json"))
	if err != nil {
		t.Fatal(err)
	}
	if cont != "" {
		t.Errorf("last page continuation = %q, want empty", cont)
	}
}

func TestParseStreamInvalidJSON(t *testing.T) {
	if _, _, err := parseStream(strings.NewReader("{not json")); err == nil {
		t.Error("expected error")
	}
}

func TestClientLoginAndPagination(t *testing.T) {
	const since = 1764000000
	var pages []string

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/greader.php/accounts/ClientLogin", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("Email") != "alice" || r.FormValue("Passwd") != "secret" {
			http.Error(w, "Error=BadAuthentication", http.StatusUnauthorized)
			return
		}
		http.ServeFile(w, r, "testdata/clientlogin.txt")
	})
	mux.HandleFunc("GET /api/greader.php/reader/api/0/stream/contents/reading-list", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "GoogleLogin auth=alice/8e6845e089457af25303abc6f53356eb60bdb5f8" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		q := r.URL.Query()
		if q.Get("ot") != "1764000000" || q.Get("n") != "200" || q.Get("output") != "json" {
			http.Error(w, "bad query "+r.URL.RawQuery, http.StatusBadRequest)
			return
		}
		pages = append(pages, q.Get("c"))
		switch q.Get("c") {
		case "":
			http.ServeFile(w, r, "testdata/stream_page1.json")
		case "1764316600000000":
			http.ServeFile(w, r, "testdata/stream_page2.json")
		default:
			http.Error(w, "unexpected continuation", http.StatusBadRequest)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx := context.Background()
	c := New(srv.URL+"/", "alice", "secret", srv.Client())
	if err := c.Login(ctx); err != nil {
		t.Fatalf("Login: %v", err)
	}
	items, err := c.Items(ctx, time.Unix(since, 0))
	if err != nil {
		t.Fatalf("Items: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("got %d items, want 3", len(items))
	}
	if items[2].Category != "Science & Nature" {
		t.Errorf("items[2].Category = %q", items[2].Category)
	}
	if want := []string{"", "1764316600000000"}; !reflect.DeepEqual(pages, want) {
		t.Errorf("pages requested = %q, want %q", pages, want)
	}
}

func TestClientLoginFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Error=BadAuthentication", http.StatusUnauthorized)
	}))
	defer srv.Close()

	c := New(srv.URL, "alice", "wrong", srv.Client())
	if err := c.Login(context.Background()); err == nil {
		t.Fatal("expected error")
	}
}
