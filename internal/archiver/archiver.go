package archiver

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/zaxlofful/rpgmaker-forum-archiver/internal/store"
)

type Submitter struct {
	store   *store.Store
	client  *http.Client
	iaKey   string
	limiter *Limiter
}

func NewSubmitter(st *store.Store, iaKey string) *Submitter {
	iaKey = strings.TrimSpace(iaKey)
	interval := 2500 * time.Millisecond
	if iaKey != "" {
		interval = time.Second
	}
	return &Submitter{
		store:   st,
		client:  &http.Client{Timeout: 45 * time.Second},
		iaKey:   iaKey,
		limiter: NewLimiter(interval),
	}
}

func (s *Submitter) SubmitAll(ctx context.Context) error {
	if err := s.store.RequeueSubmitting(ctx); err != nil {
		return err
	}
	for {
		batch, err := s.store.NextQueued(ctx, 50)
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		for _, rec := range batch {
			if err := s.store.MarkSubmitting(ctx, rec.ID); err != nil {
				return err
			}
			archiveURL, err := s.submitOne(ctx, rec.URL)
			if err != nil {
				if mErr := s.store.MarkFailed(ctx, rec.ID, store.FormatError(err)); mErr != nil {
					return mErr
				}
				continue
			}
			if err := s.store.MarkDone(ctx, rec.ID, archiveURL); err != nil {
				return err
			}
		}
	}
}

func (s *Submitter) submitOne(ctx context.Context, target string) (string, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return "", err
	}
	if s.iaKey == "" {
		escaped := url.PathEscape(target)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://web.archive.org/save/"+escaped, nil)
		if err != nil {
			return "", err
		}
		resp, err := s.client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			return "", fmt.Errorf("save failed status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		return resp.Request.URL.String(), nil
	}

	form := url.Values{}
	form.Set("url", target)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://web.archive.org/save", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "LOW "+s.iaKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", fmt.Errorf("save failed status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	if loc := resp.Header.Get("Content-Location"); loc != "" {
		if strings.HasPrefix(loc, "http") {
			return loc, nil
		}
		return "https://web.archive.org" + loc, nil
	}

	var data map[string]any
	if err := json.Unmarshal(body, &data); err == nil {
		if v, ok := data["url"].(string); ok && v != "" {
			return v, nil
		}
		if v, ok := data["original_url"].(string); ok && v != "" {
			return "https://web.archive.org/web/*/" + v, nil
		}
	}
	return "https://web.archive.org/web/*/" + target, nil
}
