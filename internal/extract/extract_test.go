package extract

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func words(n int) string {
	return strings.TrimSpace(strings.Repeat("word ", n))
}

func TestNeedsFullText(t *testing.T) {
	tests := []struct {
		name string
		text string
		want bool
	}{
		{"empty", "", true},
		{"299 words", words(299), true},
		{"300 words", words(300), false},
		{"301 words", words(301), false},
		{"extra whitespace", "  one\n\ttwo   three ", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NeedsFullText(tt.text); got != tt.want {
				t.Errorf("NeedsFullText(%d words) = %v, want %v", WordCount(tt.text), got, tt.want)
			}
		})
	}
}

func TestNeedsFullTextIgnoresMarkup(t *testing.T) {
	// 299 words wrapped in heavy markup must still need the full text.
	var b strings.Builder
	for i := range 299 {
		fmt.Fprintf(&b, `<span class="w%d"><a href="https://example.com/%d">w</a></span> `, i, i)
	}
	b.WriteString("<script>var a = 1; var b = 2;</script><style>p { color: red }</style>")

	text := HTMLToText(b.String())
	if got := WordCount(text); got != 299 {
		t.Fatalf("WordCount = %d, want 299", got)
	}
	if !NeedsFullText(text) {
		t.Error("NeedsFullText = false, want true")
	}
}

func TestHTMLToText(t *testing.T) {
	in := `<p>Hello <b>world</b>&nbsp;!</p><p>Second&amp;line</p><br/><script>alert(1)</script>`
	want := "Hello\nworld\n!\nSecond&line"
	if got := HTMLToText(in); got != want {
		t.Errorf("HTMLToText = %q, want %q", got, want)
	}
}

func TestFullText(t *testing.T) {
	body := `<!doctype html><html><head><title>Test</title></head><body>
<nav>Home About Contact</nav>
<article><h1>Title</h1>` + strings.Repeat("<p>"+words(60)+" sentence.</p>", 10) + `</article>
<footer>Copyright</footer></body></html>`

	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, body)
	}))
	defer srv.Close()

	text, err := New(srv.Client()).FullText(context.Background(), srv.URL+"/article")
	if err != nil {
		t.Fatalf("FullText: %v", err)
	}
	if gotUA != UserAgent {
		t.Errorf("User-Agent = %q, want %q", gotUA, UserAgent)
	}
	if n := WordCount(text); n < 600 {
		t.Errorf("WordCount = %d, want at least 600", n)
	}
	if strings.Contains(text, "Copyright") {
		t.Error("footer leaked into extracted text")
	}
}

func TestFullTextErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pdf":
			w.Header().Set("Content-Type", "application/pdf")
			fmt.Fprint(w, "%PDF-1.4")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	e := New(srv.Client())
	for _, u := range []string{srv.URL + "/missing", srv.URL + "/pdf", "ftp://example.com/x", ""} {
		if _, err := e.FullText(context.Background(), u); err == nil {
			t.Errorf("FullText(%q): expected error", u)
		}
	}
}
