package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/zaxlofful/rpgmaker-forum-archiver/internal/archiver"
	"github.com/zaxlofful/rpgmaker-forum-archiver/internal/crawler"
	"github.com/zaxlofful/rpgmaker-forum-archiver/internal/report"
	"github.com/zaxlofful/rpgmaker-forum-archiver/internal/store"
)

type options struct {
	dbPath    string
	iaKey     string
	crawlRate float64
	logLevel  string
}

func main() {
	opt := &options{}
	root := &cobra.Command{
		Use:   "archiver",
		Short: "RPG Maker forum archiver",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAll(cmd.Context(), opt)
		},
	}

	root.PersistentFlags().StringVar(&opt.dbPath, "db", "state.db", "Path to SQLite state file")
	root.PersistentFlags().StringVar(&opt.iaKey, "ia-key", "", "archive.org key in ACCESS:SECRET format")
	root.PersistentFlags().Float64Var(&opt.crawlRate, "crawl-rate", 2.0, "Seconds between forum requests")
	root.PersistentFlags().StringVar(&opt.logLevel, "log-level", "info", "debug | info | warn | error")

	root.AddCommand(&cobra.Command{
		Use:   "crawl",
		Short: "Discover forum URLs and populate queue",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCrawl(cmd.Context(), opt)
		},
	})
	root.AddCommand(&cobra.Command{
		Use:   "submit",
		Short: "Submit queued URLs to archive.org",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSubmit(cmd.Context(), opt)
		},
	})
	root.AddCommand(&cobra.Command{
		Use:   "run",
		Short: "Run crawl then submit",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAll(cmd.Context(), opt)
		},
	})
	root.AddCommand(&cobra.Command{
		Use:   "status",
		Short: "Show queue and archive progress",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStatus(cmd.Context(), opt)
		},
	})

	if err := root.Execute(); err != nil {
		log.Fatal(err)
	}
}

func openStore(ctx context.Context, opt *options) (*store.Store, error) {
	st, err := store.Open(opt.dbPath)
	if err != nil {
		return nil, err
	}
	if err := st.Init(ctx); err != nil {
		_ = st.Close()
		return nil, err
	}
	return st, nil
}

func resolvedIAKey(flagValue string) string {
	if strings.TrimSpace(flagValue) != "" {
		return strings.TrimSpace(flagValue)
	}
	return strings.TrimSpace(os.Getenv("IA_KEY"))
}

func runCrawl(ctx context.Context, opt *options) error {
	st, err := openStore(ctx, opt)
	if err != nil {
		return err
	}
	defer st.Close()

	if err := st.RequeueSubmitting(ctx); err != nil {
		return err
	}
	c := crawler.New(st, opt.crawlRate)
	if err := c.Crawl(ctx); err != nil {
		return err
	}
	if strings.EqualFold(opt.logLevel, "debug") || strings.EqualFold(opt.logLevel, "info") {
		return report.PrintStatus(ctx, os.Stdout, st)
	}
	return nil
}

func runSubmit(ctx context.Context, opt *options) error {
	st, err := openStore(ctx, opt)
	if err != nil {
		return err
	}
	defer st.Close()

	s := archiver.NewSubmitter(st, resolvedIAKey(opt.iaKey))
	if err := s.SubmitAll(ctx); err != nil {
		return err
	}
	if strings.EqualFold(opt.logLevel, "debug") || strings.EqualFold(opt.logLevel, "info") {
		return report.PrintStatus(ctx, os.Stdout, st)
	}
	return nil
}

func runAll(ctx context.Context, opt *options) error {
	if err := runCrawl(ctx, opt); err != nil {
		return fmt.Errorf("crawl step failed: %w", err)
	}
	if err := runSubmit(ctx, opt); err != nil {
		return fmt.Errorf("submit step failed: %w", err)
	}
	return nil
}

func runStatus(ctx context.Context, opt *options) error {
	st, err := openStore(ctx, opt)
	if err != nil {
		return err
	}
	defer st.Close()
	return report.PrintStatus(ctx, os.Stdout, st)
}
