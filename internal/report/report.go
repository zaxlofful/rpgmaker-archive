package report

import (
	"context"
	"fmt"
	"io"

	"github.com/zaxlofful/rpgmaker-forum-archiver/internal/store"
)

func PrintStatus(ctx context.Context, out io.Writer, st *store.Store) error {
	stats, err := st.Stats(ctx)
	if err != nil {
		return err
	}
	pct := 0.0
	if stats.Total > 0 {
		pct = (float64(stats.Done) / float64(stats.Total)) * 100
	}
	_, err = fmt.Fprintf(out,
		"Total: %d\nQueued: %d\nSubmitting: %d\nDone: %d\nFailed: %d\nProgress: %.2f%%\n",
		stats.Total, stats.Queued, stats.Submitting, stats.Done, stats.Failed, pct)
	return err
}
