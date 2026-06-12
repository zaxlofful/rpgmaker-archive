package crawler

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/zaxlofful/rpgmaker-forum-archiver/internal/store"
)

const UserAgent = "RPGMakerForumArchiver/1.0 (archiving before Dec-2026 closure; +https://web.archive.org)"

type Crawler struct {
	store  *store.Store
	client *http.Client
	rate   time.Duration

	mu          sync.Mutex
	lastRequest time.Time
}

func New(st *store.Store, rateSeconds float64) *Crawler {
	d := time.Duration(rateSeconds * float64(time.Second))
	if d <= 0 {
		d = 2 * time.Second
	}
	return &Crawler{
		store:  st,
		client: &http.Client{Timeout: 30 * time.Second},
		rate:   d,
	}
}

func (c *Crawler) Crawl(ctx context.Context) error {
	root := "https://forums.rpgmakerweb.com/"
	if err := c.seedFromPage(ctx, root); err != nil {
		return err
	}
	if err := c.expandForumsAndCategories(ctx); err != nil {
		return err
	}
	if err := c.expandThreads(ctx); err != nil {
		return err
	}
	return nil
}

func (c *Crawler) seedFromPage(ctx context.Context, pageURL string) error {
	doc, base, err := c.fetchDocument(ctx, pageURL)
	if err != nil {
		return err
	}
	return c.extractAndEnqueue(ctx, doc, base)
}

func (c *Crawler) expandForumsAndCategories(ctx context.Context) error {
	for {
		records, err := c.store.ListByTypes(ctx, "forum", "category")
		if err != nil {
			return err
		}
		progressed := false
		for _, rec := range records {
			if IsPageVariant(rec.URL) {
				continue
			}
			stateKey := store.CrawlStateKey("expanded", rec.URL)
			done, err := c.store.HasCrawlState(ctx, stateKey)
			if err != nil {
				return err
			}
			if done {
				continue
			}

			if err := c.store.SetStatusByURL(ctx, rec.URL, "submitting"); err != nil {
				return err
			}
			if err := c.expandPaginatedCollection(ctx, rec.URL); err != nil {
				_ = c.store.SetStatusByURL(ctx, rec.URL, "queued")
				return err
			}
			if err := c.store.SetCrawlState(ctx, stateKey, store.NowRFC3339()); err != nil {
				_ = c.store.SetStatusByURL(ctx, rec.URL, "queued")
				return err
			}
			if err := c.store.SetStatusByURL(ctx, rec.URL, "queued"); err != nil {
				return err
			}
			progressed = true
		}
		if !progressed {
			return nil
		}
	}
}

func (c *Crawler) expandThreads(ctx context.Context) error {
	for {
		records, err := c.store.ListByTypes(ctx, "thread")
		if err != nil {
			return err
		}
		progressed := false
		for _, rec := range records {
			if IsPageVariant(rec.URL) {
				continue
			}
			stateKey := store.CrawlStateKey("thread-expanded", rec.URL)
			done, err := c.store.HasCrawlState(ctx, stateKey)
			if err != nil {
				return err
			}
			if done {
				continue
			}

			doc, base, err := c.fetchDocument(ctx, rec.URL)
			if err != nil {
				return err
			}
			if err := c.extractAndEnqueue(ctx, doc, base); err != nil {
				return err
			}
			lastPage := ExtractLastPage(doc)
			for p := 2; p <= lastPage; p++ {
				pageURL := BuildPageURL(rec.URL, p)
				meta, ok := Classify(pageURL)
				if !ok {
					continue
				}
				if err := c.store.Enqueue(ctx, pageURL, meta.Type, meta.Priority); err != nil {
					return err
				}
			}
			if err := c.store.SetCrawlState(ctx, stateKey, store.NowRFC3339()); err != nil {
				return err
			}
			progressed = true
		}
		if !progressed {
			return nil
		}
	}
}

func (c *Crawler) expandPaginatedCollection(ctx context.Context, baseURL string) error {
	doc, base, err := c.fetchDocument(ctx, baseURL)
	if err != nil {
		return err
	}
	if err := c.extractAndEnqueue(ctx, doc, base); err != nil {
		return err
	}
	lastPage := ExtractLastPage(doc)
	for p := 2; p <= lastPage; p++ {
		pageURL := BuildPageURL(baseURL, p)
		meta, ok := Classify(pageURL)
		if ok {
			if err := c.store.Enqueue(ctx, pageURL, meta.Type, meta.Priority); err != nil {
				return err
			}
		}
		d, b, err := c.fetchDocument(ctx, pageURL)
		if err != nil {
			return err
		}
		if err := c.extractAndEnqueue(ctx, d, b); err != nil {
			return err
		}
	}
	return nil
}

func (c *Crawler) extractAndEnqueue(ctx context.Context, doc *goquery.Document, base *url.URL) error {
	var firstErr error
	doc.Find("a[href]").Each(func(_ int, s *goquery.Selection) {
		if firstErr != nil {
			return
		}
		href, ok := s.Attr("href")
		if !ok {
			return
		}
		normalized, ok := Normalize(href, base)
		if !ok {
			return
		}
		meta, ok := Classify(normalized)
		if !ok {
			return
		}
		if err := c.store.Enqueue(ctx, normalized, meta.Type, meta.Priority); err != nil {
			firstErr = err
		}
	})
	return firstErr
}

func (c *Crawler) fetchDocument(ctx context.Context, rawURL string) (*goquery.Document, *url.URL, error) {
	if err := c.waitForRate(ctx); err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", UserAgent)

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, nil, fmt.Errorf("fetch %s: status=%d body=%s", rawURL, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, nil, err
	}
	return doc, resp.Request.URL, nil
}

func (c *Crawler) waitForRate(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lastRequest.IsZero() {
		c.lastRequest = time.Now()
		return nil
	}
	next := c.lastRequest.Add(c.rate)
	d := time.Until(next)
	if d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	c.lastRequest = time.Now()
	return nil
}
