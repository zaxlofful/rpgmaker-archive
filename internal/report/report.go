package report

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"rpgmaker-archive/internal/inventory"
)

// Summary is a computed snapshot of crawl and archive progress.
type Summary struct {
	TotalDiscovered int
	Archived        int
	Failed          int
	Excluded        int
	Pending         int
	ByType          map[string]TypeSummary
}

// TypeSummary contains discovered and archived counts by URL type.
type TypeSummary struct {
	Discovered int
	Archived   int
}

// BuildSummary computes status metrics from inventory ledgers.
func BuildSummary(inventoryDir string) (Summary, error) {
	store := inventory.NewStore(inventoryDir)
	discovered, err := store.LoadDiscovered()
	if err != nil {
		return Summary{}, err
	}

	archivedSet, err := loadURLSet(store.ArchivedPath)
	if err != nil {
		return Summary{}, err
	}
	failedSet, err := loadURLSet(store.FailedPath)
	if err != nil {
		return Summary{}, err
	}
	excludedSet, err := loadURLSet(store.ExcludedPath)
	if err != nil {
		return Summary{}, err
	}

	s := Summary{
		TotalDiscovered: len(discovered),
		Archived:        len(archivedSet),
		Failed:          len(failedSet),
		Excluded:        len(excludedSet),
		ByType:          map[string]TypeSummary{},
	}

	for u, rec := range discovered {
		t := rec.URLType
		if t == "" {
			t = "unknown"
		}
		entry := s.ByType[t]
		entry.Discovered++
		if _, ok := archivedSet[u]; ok {
			entry.Archived++
		}
		s.ByType[t] = entry
	}

	s.Pending = s.TotalDiscovered - s.Archived - s.Failed - s.Excluded
	if s.Pending < 0 {
		s.Pending = 0
	}
	return s, nil
}

// Render returns a text report from the summary.
func (s Summary) Render() string {
	percent := 0.0
	if s.TotalDiscovered > 0 {
		percent = (float64(s.Archived) / float64(s.TotalDiscovered)) * 100
	}
	bar := renderBar(percent)

	var b strings.Builder
	b.WriteString("RPG Maker Forum Preservation - Status\n")
	b.WriteString(fmt.Sprintf("  Total URLs discovered : %10d\n", s.TotalDiscovered))
	b.WriteString(fmt.Sprintf("  Archived              : %10d\n", s.Archived))
	b.WriteString(fmt.Sprintf("  Pending               : %10d\n", s.Pending))
	b.WriteString(fmt.Sprintf("  Failed                : %10d\n", s.Failed))
	b.WriteString(fmt.Sprintf("  Excluded              : %10d\n", s.Excluded))
	b.WriteString(fmt.Sprintf("  Progress              : [%s] %.1f%%\n", bar, percent))
	b.WriteString("\n  By type:\n")

	keys := make([]string, 0, len(s.ByType))
	for k := range s.ByType {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := s.ByType[k]
		b.WriteString(fmt.Sprintf("    %-18s: %6d / %6d archived\n", k, v.Archived, v.Discovered))
	}
	return b.String()
}

func renderBar(percent float64) string {
	const width = 40
	filled := int((percent / 100.0) * width)
	if filled < 0 {
		filled = 0
	}
	if filled > width {
		filled = width
	}
	return strings.Repeat("#", filled) + strings.Repeat("-", width-filled)
}

func loadURLSet(path string) (map[string]struct{}, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]struct{}{}, nil
		}
		return nil, err
	}
	defer f.Close()

	out := map[string]struct{}{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" {
			continue
		}
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return nil, err
		}
		u, _ := row["url"].(string)
		if u != "" {
			out[u] = struct{}{}
		}
	}
	if err := s.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
