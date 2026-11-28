package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"forage/internal/config"
	"forage/internal/extract"
	"forage/internal/freshrss"
	"forage/internal/store"
)

const (
	firstRunWindow   = 3 * 24 * time.Hour
	extractorWorkers = 4
)

type collectStats struct {
	Fetched       int
	Skipped       int
	Extracted     int
	ExtractFailed int
	Inserted      int
}

type collector struct {
	store     *store.Store
	client    *freshrss.Client
	extractor *extract.Extractor
	log       *slog.Logger
	now       func() time.Time
}

func runCollect(ctx context.Context, args []string, log *slog.Logger) error {
	fs := flag.NewFlagSet("collect", flag.ContinueOnError)
	configPath := fs.String("config", "config.yaml", "path to the config file")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}

	st, err := store.Open(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer st.Close()

	c := &collector{
		store:     st,
		client:    freshrss.New(cfg.FreshRSS.URL, cfg.FreshRSS.User, cfg.FreshRSS.Password, nil),
		extractor: extract.New(nil),
		log:       log,
		now:       time.Now,
	}
	_, err = c.run(ctx)
	return err
}

type processed struct {
	article       store.Article
	extracted     bool
	extractFailed bool
}

func (c *collector) run(ctx context.Context) (collectStats, error) {
	var stats collectStats
	start := c.now()

	since, ok, err := c.store.LastCollectAt(ctx)
	if err != nil {
		return stats, err
	}
	if !ok {
		since = start.Add(-firstRunWindow)
		c.log.Info("first collection", "since", since.Format(time.RFC3339))
	} else {
		c.log.Info("collecting", "since", since.Format(time.RFC3339))
	}

	if err := c.client.Login(ctx); err != nil {
		return stats, err
	}
	categories, err := c.client.Categories(ctx)
	if err != nil {
		return stats, err
	}
	c.log.Info("categories", "count", len(categories))

	items, err := c.client.Items(ctx, since)
	if err != nil {
		return stats, err
	}
	stats.Fetched = len(items)
	c.log.Info("items fetched", "count", stats.Fetched)

	var pending []freshrss.Item
	seen := make(map[string]bool, len(items))
	for _, it := range items {
		if seen[it.ID] {
			stats.Skipped++
			continue
		}
		seen[it.ID] = true

		exists, err := c.store.Exists(ctx, it.ID)
		if err != nil {
			return stats, err
		}
		if exists {
			stats.Skipped++
			continue
		}
		pending = append(pending, it)
	}

	for p := range c.process(ctx, pending) {
		if ctx.Err() != nil {
			break
		}
		if p.extracted {
			stats.Extracted++
		}
		if p.extractFailed {
			stats.ExtractFailed++
		}
		inserted, err := c.store.InsertArticle(ctx, p.article)
		if err != nil {
			return stats, err
		}
		if inserted {
			stats.Inserted++
		}
	}
	if err := ctx.Err(); err != nil {
		return stats, fmt.Errorf("collection interrupted: %w", err)
	}

	if err := c.store.SetLastCollectAt(ctx, start); err != nil {
		return stats, err
	}

	c.log.Info("collection done",
		"fetched", stats.Fetched,
		"skipped", stats.Skipped,
		"extracted", stats.Extracted,
		"extract_failed", stats.ExtractFailed,
		"inserted", stats.Inserted,
		"duration", c.now().Sub(start).Round(time.Millisecond),
	)
	return stats, nil
}

// process builds the stored article for each item, fetching the full text
// of short summaries concurrently.
func (c *collector) process(ctx context.Context, items []freshrss.Item) <-chan processed {
	in := make(chan freshrss.Item)
	out := make(chan processed)

	var wg sync.WaitGroup
	for range extractorWorkers {
		wg.Go(func() {
			for it := range in {
				p := c.processItem(ctx, it)
				if ctx.Err() != nil {
					continue
				}
				out <- p
			}
		})
	}

	go func() {
		defer close(in)
		for _, it := range items {
			select {
			case in <- it:
			case <-ctx.Done():
				return
			}
		}
	}()

	go func() {
		wg.Wait()
		close(out)
	}()
	return out
}

func (c *collector) processItem(ctx context.Context, it freshrss.Item) processed {
	text := extract.HTMLToText(it.SummaryHTML)
	p := processed{}

	if extract.NeedsFullText(text) {
		full, err := c.fullText(ctx, it.URL)
		switch {
		case err != nil:
			p.extractFailed = true
			if ctx.Err() == nil {
				c.log.Warn("extraction failed, keeping summary", "id", it.ID, "url", it.URL, "err", err)
			}
		case extract.WordCount(full) > extract.WordCount(text):
			text = full
			p.extracted = true
		}
	}

	p.article = store.Article{
		ID:          it.ID,
		URL:         it.URL,
		Title:       it.Title,
		Category:    it.Category,
		Source:      it.Source,
		PublishedAt: it.Published,
		Content:     text,
		WordCount:   extract.WordCount(text),
		CollectedAt: c.now(),
	}
	return p
}

func (c *collector) fullText(ctx context.Context, url string) (string, error) {
	if url == "" {
		return "", errors.New("no url")
	}
	return c.extractor.FullText(ctx, url)
}
