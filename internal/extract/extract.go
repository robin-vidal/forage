// Package extract turns HTML into plain text and fetches full article text.
package extract

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-shiori/go-readability"
	"golang.org/x/net/html"
)

const (
	// MinWords is the summary length below which the full article is fetched.
	MinWords = 300
	// UserAgent identifies forage when downloading articles.
	UserAgent = "forage/0.1 (+personal feed reader)"
	// Timeout bounds the download and parsing of a single article.
	Timeout = 15 * time.Second

	maxBodySize = 5 << 20
)

// WordCount returns the number of whitespace separated words in text.
func WordCount(text string) int {
	return len(strings.Fields(text))
}

// NeedsFullText reports whether text is too short to be used as is.
func NeedsFullText(text string) bool {
	return WordCount(text) < MinWords
}

// HTMLToText strips tags from s and returns its text content.
func HTMLToText(s string) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	skip := 0
	for {
		switch z.Next() {
		case html.ErrorToken:
			return normalize(b.String())
		case html.StartTagToken:
			name, _ := z.TagName()
			if isSkipped(string(name)) {
				skip++
			}
			b.WriteByte('\n')
		case html.EndTagToken:
			name, _ := z.TagName()
			if isSkipped(string(name)) && skip > 0 {
				skip--
			}
			b.WriteByte('\n')
		case html.SelfClosingTagToken:
			b.WriteByte('\n')
		case html.TextToken:
			if skip == 0 {
				b.Write(z.Text())
			}
		}
	}
}

func isSkipped(tag string) bool {
	switch tag {
	case "script", "style", "noscript", "template":
		return true
	}
	return false
}

// normalize collapses whitespace inside lines and drops empty lines.
func normalize(s string) string {
	var lines []string
	for line := range strings.SplitSeq(s, "\n") {
		if line = strings.Join(strings.Fields(line), " "); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// Extractor downloads pages and extracts their main text.
type Extractor struct {
	http *http.Client
}

// New returns an Extractor using httpClient, or a default client if nil.
func New(httpClient *http.Client) *Extractor {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Extractor{http: httpClient}
}

// FullText downloads rawURL and returns the readable text of the page.
func (e *Extractor) FullText(ctx context.Context, rawURL string) (string, error) {
	pageURL, err := url.Parse(rawURL)
	if err != nil || (pageURL.Scheme != "http" && pageURL.Scheme != "https") {
		return "", fmt.Errorf("invalid url %q", rawURL)
	}

	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")

	resp, err := e.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		mediaType, _, _ := mime.ParseMediaType(ct)
		if mediaType != "text/html" && mediaType != "application/xhtml+xml" {
			return "", fmt.Errorf("unsupported content type %q", mediaType)
		}
	}

	article, err := readability.FromReader(io.LimitReader(resp.Body, maxBodySize), pageURL)
	if err != nil {
		return "", fmt.Errorf("readability: %w", err)
	}
	text := normalize(article.TextContent)
	if text == "" {
		return "", errors.New("no readable content")
	}
	return text, nil
}
