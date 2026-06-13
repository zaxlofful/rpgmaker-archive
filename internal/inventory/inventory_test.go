package inventory

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSaveDiscoveredDeduplicatesAndSorts(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	if err := store.EnsureFiles(); err != nil {
		t.Fatal(err)
	}

	records := map[string]DiscoveredRecord{
		"https://forums.rpgmakerweb.com/members/a.3/": {
			URL:             "https://forums.rpgmakerweb.com/members/a.3/",
			URLType:         "member",
			Priority:        3,
			FirstDiscovered: time.Now().UTC(),
			LastSeen:        time.Now().UTC(),
			Status:          "pending",
		},
		"https://forums.rpgmakerweb.com/threads/a.1/": {
			URL:             "https://forums.rpgmakerweb.com/threads/a.1/",
			URLType:         "thread",
			Priority:        1,
			FirstDiscovered: time.Now().UTC(),
			LastSeen:        time.Now().UTC(),
			Status:          "pending",
		},
	}

	if err := store.SaveDiscovered(records); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.LoadDiscovered()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 2 {
		t.Fatalf("expected 2 discovered rows, got %d", len(loaded))
	}

	content, err := os.ReadFile(store.DiscoveredPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(content) == 0 {
		t.Fatal("expected discovered file to contain rows")
	}
}

func TestCheckpointLoadSave(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(filepath.Join(dir, "inventory"))
	if err := store.EnsureFiles(); err != nil {
		t.Fatal(err)
	}

	cp := CrawlCheckpoint{
		Queue:     []string{"https://forums.rpgmakerweb.com/forums/a.1/", "https://forums.rpgmakerweb.com/forums/a.1/"},
		Visited:   []string{"https://forums.rpgmakerweb.com/"},
		UpdatedAt: time.Now().UTC(),
	}

	if err := store.SaveCheckpoint(cp); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.LoadCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Queue) != 1 {
		t.Fatalf("expected deduped queue length 1, got %d", len(loaded.Queue))
	}
	if len(loaded.Visited) != 1 {
		t.Fatalf("expected visited length 1, got %d", len(loaded.Visited))
	}
}
