package inventory

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DiscoveredRecord is the canonical discovered URL inventory row.
type DiscoveredRecord struct {
	URL             string    `json:"url"`
	URLType         string    `json:"url_type"`
	Priority        int       `json:"priority"`
	FirstDiscovered time.Time `json:"first_discovered"`
	LastSeen        time.Time `json:"last_seen"`
	Status          string    `json:"status"`
}

// CrawlCheckpoint stores resumable queue and visited state.
type CrawlCheckpoint struct {
	Queue     []string  `json:"queue"`
	Visited   []string  `json:"visited"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Store describes all inventory file paths.
type Store struct {
	Dir               string
	DiscoveredPath    string
	ArchivedPath      string
	FailedPath        string
	ExcludedPath      string
	CheckpointPath    string
	checkpointStarted bool
}

// NewStore creates a Store for a given inventory directory.
func NewStore(dir string) *Store {
	return &Store{
		Dir:            dir,
		DiscoveredPath: filepath.Join(dir, "discovered_urls.jsonl"),
		ArchivedPath:   filepath.Join(dir, "archived_urls.jsonl"),
		FailedPath:     filepath.Join(dir, "failed_urls.jsonl"),
		ExcludedPath:   filepath.Join(dir, "excluded_urls.jsonl"),
		CheckpointPath: filepath.Join(dir, "crawl_checkpoints.json"),
	}
}

// EnsureFiles creates required inventory files when absent.
func (s *Store) EnsureFiles() error {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	for _, p := range []string{s.DiscoveredPath, s.ArchivedPath, s.FailedPath, s.ExcludedPath} {
		if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
			if err := os.WriteFile(p, []byte{}, 0o644); err != nil {
				return err
			}
		}
	}
	if _, err := os.Stat(s.CheckpointPath); errors.Is(err, os.ErrNotExist) {
		initial := CrawlCheckpoint{Queue: []string{}, Visited: []string{}, UpdatedAt: time.Now().UTC()}
		if err := writeAtomicJSON(s.CheckpointPath, initial); err != nil {
			return err
		}
	}
	return nil
}

// LoadDiscovered reads discovered URLs into a deduplicated map.
func (s *Store) LoadDiscovered() (map[string]DiscoveredRecord, error) {
	rows, err := readJSONLLines[DiscoveredRecord](s.DiscoveredPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]DiscoveredRecord{}, nil
		}
		return nil, err
	}
	out := make(map[string]DiscoveredRecord, len(rows))
	for _, r := range rows {
		if r.URL == "" {
			continue
		}
		if existing, ok := out[r.URL]; ok {
			if existing.FirstDiscovered.IsZero() || (!r.FirstDiscovered.IsZero() && r.FirstDiscovered.Before(existing.FirstDiscovered)) {
				existing.FirstDiscovered = r.FirstDiscovered
			}
			if r.LastSeen.After(existing.LastSeen) {
				existing.LastSeen = r.LastSeen
			}
			if existing.Status == "" {
				existing.Status = "pending"
			}
			out[r.URL] = existing
			continue
		}
		if r.Status == "" {
			r.Status = "pending"
		}
		out[r.URL] = r
	}
	return out, nil
}

// SaveDiscovered writes deduplicated discovered URLs atomically and deterministically.
func (s *Store) SaveDiscovered(records map[string]DiscoveredRecord) error {
	items := make([]DiscoveredRecord, 0, len(records))
	for _, r := range records {
		if r.URL == "" {
			continue
		}
		if r.Status == "" {
			r.Status = "pending"
		}
		items = append(items, r)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Priority != items[j].Priority {
			return items[i].Priority < items[j].Priority
		}
		if items[i].URLType != items[j].URLType {
			return items[i].URLType < items[j].URLType
		}
		return items[i].URL < items[j].URL
	})

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, row := range items {
		if err := enc.Encode(row); err != nil {
			return err
		}
	}

	return writeAtomicBytes(s.DiscoveredPath, buf.Bytes())
}

// LoadCheckpoint reads the crawl checkpoint file.
func (s *Store) LoadCheckpoint() (CrawlCheckpoint, error) {
	bytesData, err := os.ReadFile(s.CheckpointPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return CrawlCheckpoint{}, nil
		}
		return CrawlCheckpoint{}, err
	}
	if len(strings.TrimSpace(string(bytesData))) == 0 {
		return CrawlCheckpoint{}, nil
	}
	var cp CrawlCheckpoint
	if err := json.Unmarshal(bytesData, &cp); err != nil {
		return CrawlCheckpoint{}, err
	}
	return cp, nil
}

// SaveCheckpoint writes queue and visited state atomically.
func (s *Store) SaveCheckpoint(cp CrawlCheckpoint) error {
	cp.Queue = dedupeSorted(cp.Queue)
	cp.Visited = dedupeSorted(cp.Visited)
	cp.UpdatedAt = time.Now().UTC()
	return writeAtomicJSON(s.CheckpointPath, cp)
}

func dedupeSorted(items []string) []string {
	set := make(map[string]struct{}, len(items))
	for _, item := range items {
		if item == "" {
			continue
		}
		set[item] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func readJSONLLines[T any](path string) ([]T, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	out := make([]T, 0)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var value T
		if err := json.Unmarshal([]byte(line), &value); err != nil {
			return nil, fmt.Errorf("parse jsonl line: %w", err)
		}
		out = append(out, value)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
