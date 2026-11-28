// Package freshrss is a minimal client for the FreshRSS Google Reader API.
package freshrss

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const pageSize = 200

// Item is an article returned by the stream API.
type Item struct {
	ID          string
	Title       string
	URL         string
	Published   time.Time
	Category    string
	Source      string
	SummaryHTML string
}

// Client talks to the FreshRSS Google Reader API.
type Client struct {
	baseURL  string
	user     string
	password string
	http     *http.Client
	token    string
}

// New returns a client for the FreshRSS instance at baseURL.
func New(baseURL, user, password string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{
		baseURL:  strings.TrimRight(baseURL, "/") + "/api/greader.php",
		user:     user,
		password: password,
		http:     httpClient,
	}
}

// Login authenticates and stores the token for subsequent requests.
func (c *Client) Login(ctx context.Context) error {
	form := url.Values{"Email": {c.user}, "Passwd": {c.password}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/accounts/ClientLogin", strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	body, err := c.do(req)
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}
	defer body.Close()

	token, err := parseAuth(body)
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}
	c.token = token
	return nil
}

// Categories returns the names of the user's labels.
func (c *Client) Categories(ctx context.Context) ([]string, error) {
	body, err := c.get(ctx, "/reader/api/0/tag/list", url.Values{"output": {"json"}})
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	defer body.Close()

	names, err := parseTagList(body)
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	return names, nil
}

// Items returns all items of the reading list newer than since, following pagination.
func (c *Client) Items(ctx context.Context, since time.Time) ([]Item, error) {
	var all []Item
	continuation := ""
	for {
		q := url.Values{
			"output": {"json"},
			"n":      {strconv.Itoa(pageSize)},
			"ot":     {strconv.FormatInt(since.Unix(), 10)},
		}
		if continuation != "" {
			q.Set("c", continuation)
		}

		items, next, err := c.itemsPage(ctx, q)
		if err != nil {
			return nil, fmt.Errorf("fetch items: %w", err)
		}
		all = append(all, items...)

		if next == "" || next == continuation {
			return all, nil
		}
		continuation = next
	}
}

func (c *Client) itemsPage(ctx context.Context, q url.Values) ([]Item, string, error) {
	body, err := c.get(ctx, "/reader/api/0/stream/contents/reading-list", q)
	if err != nil {
		return nil, "", err
	}
	defer body.Close()
	return parseStream(body)
}

func (c *Client) get(ctx context.Context, path string, q url.Values) (io.ReadCloser, error) {
	if c.token == "" {
		return nil, errors.New("not logged in")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "GoogleLogin auth="+c.token)
	return c.do(req)
}

func (c *Client) do(req *http.Request) (io.ReadCloser, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("%s %s: status %d: %s", req.Method, req.URL.Path, resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return resp.Body, nil
}

func parseAuth(r io.Reader) (string, error) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		if token, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "Auth="); ok && token != "" {
			return token, nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", errors.New("no Auth token in response")
}

func parseTagList(r io.Reader) ([]string, error) {
	var resp struct {
		Tags []struct {
			ID string `json:"id"`
		} `json:"tags"`
	}
	if err := json.NewDecoder(r).Decode(&resp); err != nil {
		return nil, fmt.Errorf("decode tag list: %w", err)
	}

	var names []string
	for _, t := range resp.Tags {
		if name, ok := labelName(t.ID); ok {
			names = append(names, name)
		}
	}
	return names, nil
}

func parseStream(r io.Reader) ([]Item, string, error) {
	var resp struct {
		Continuation string `json:"continuation"`
		Items        []struct {
			ID         string   `json:"id"`
			Title      string   `json:"title"`
			Published  int64    `json:"published"`
			Categories []string `json:"categories"`
			Alternate  []struct {
				Href string `json:"href"`
			} `json:"alternate"`
			Origin struct {
				Title string `json:"title"`
			} `json:"origin"`
			Summary struct {
				Content string `json:"content"`
			} `json:"summary"`
		} `json:"items"`
	}
	if err := json.NewDecoder(r).Decode(&resp); err != nil {
		return nil, "", fmt.Errorf("decode stream: %w", err)
	}

	items := make([]Item, 0, len(resp.Items))
	for _, it := range resp.Items {
		item := Item{
			ID:          it.ID,
			Title:       it.Title,
			Published:   time.Unix(it.Published, 0),
			Source:      it.Origin.Title,
			SummaryHTML: it.Summary.Content,
		}
		if len(it.Alternate) > 0 {
			item.URL = it.Alternate[0].Href
		}
		for _, cat := range it.Categories {
			if name, ok := labelName(cat); ok {
				item.Category = name
				break
			}
		}
		items = append(items, item)
	}
	return items, resp.Continuation, nil
}

// labelName extracts <Name> from an id of the form user/-/label/<Name>.
func labelName(id string) (string, bool) {
	name, ok := strings.CutPrefix(id, "user/-/label/")
	if !ok || name == "" {
		return "", false
	}
	return name, true
}
