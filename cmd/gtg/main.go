package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/i-execute/GTG/internal/tlgen"
	"github.com/i-execute/GTG/schema"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "schema" || len(os.Args) < 3 {
		usage()
		os.Exit(2)
	}
	command := os.Args[2]
	args := flag.NewFlagSet("gtg schema "+command, flag.ContinueOnError)
	cacheFlag := args.String("cache", defaultCacheDir(), "schema cache directory")
	allowLower := args.Bool("allow-lower", false, "accept a layer below the builtin one")
	timeout := args.Duration("timeout", 45*time.Second, "network timeout for fetch")
	if err := args.Parse(os.Args[3:]); err != nil {
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	var err error
	switch command {
	case "fetch":
		err = runFetch(ctx, *cacheFlag)
	case "diff":
		err = runDiff(*cacheFlag)
	case "verify":
		err = runVerify(ctx, *cacheFlag, *allowLower)
	case "use":
		if args.NArg() != 1 {
			err = fmt.Errorf("usage: gtg schema use <pinned|track|offline>")
			break
		}
		err = runUse(*cacheFlag, args.Arg(0))
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "gtg schema:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: gtg schema fetch|diff|verify|use [flags]")
}

func defaultCacheDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join("gtg-schema-cache")
	}
	return filepath.Join(home, ".gtg", "schema-cache")
}

func newStore(cacheDir string) (*schema.DesktopStore, error) {
	return schema.NewDesktop(schema.DesktopOptions{Dir: cacheDir})
}

func validateOptions(allowLower bool) schema.ValidateOptions {
	return schema.ValidateOptions{
		BuiltinLayer: tlgen.Layer,
		BuiltinDecls: len(tlgen.Schema().Declarations()),
		AllowLower:   allowLower,
	}
}

func runFetch(ctx context.Context, cacheDir string) error {
	store, err := newStore(cacheDir)
	if err != nil {
		return err
	}
	previous, previousErr := store.Load()
	bundle, err := store.Fetch(ctx)
	if err != nil {
		return err
	}
	report, _, err := schema.Validate(ctx, bundle, validateOptions(false))
	if err != nil {
		if previousErr == nil {
			_ = store.Restore(previous)
		}
		return fmt.Errorf("rejected, previous cache state kept: %v", err)
	}
	printReport(report)
	mode, _ := schema.ReadMode(cacheDir)
	fmt.Printf("mode=%s cache=%s\n", mode, cacheDir)
	return nil
}

func runDiff(cacheDir string) error {
	store, err := newStore(cacheDir)
	if err != nil {
		return err
	}
	bundle, err := store.Load()
	if err != nil {
		return fmt.Errorf("cache unavailable (run gtg schema fetch): %v", err)
	}
	cacheSchema, err := schema.BuildSchema(bundle.API, bundle.MTProto)
	if err != nil {
		return err
	}
	report := schema.DiffSchemas(cacheSchema, tlgen.Schema())
	report.CacheLayer = bundle.Meta.Layer
	report.BuiltinLayer = tlgen.Layer
	fmt.Println(report.Summary())
	for _, line := range report.Examples(10) {
		fmt.Println(line)
	}
	return nil
}

func runVerify(ctx context.Context, cacheDir string, allowLower bool) error {
	store, err := newStore(cacheDir)
	if err != nil {
		return err
	}
	bundle, err := store.Load()
	if err != nil {
		return fmt.Errorf("cache unavailable (run gtg schema fetch): %v", err)
	}
	report, _, err := schema.Validate(ctx, bundle, validateOptions(allowLower))
	if err != nil {
		return err
	}
	printReport(report)
	return nil
}

func runUse(cacheDir, value string) error {
	mode, err := schema.ParseMode(value)
	if err != nil {
		return err
	}
	if err := schema.WriteMode(cacheDir, mode); err != nil {
		return err
	}
	fmt.Printf("schema mode=%s cache=%s\n", mode, cacheDir)
	return nil
}

func printReport(report schema.Report) {
	fmt.Printf("layer=%d builtin=%d declarations=%d constructors=%d methods=%d crc=%.3f (%d/%d)\n",
		report.Layer, report.BuiltinLayer, report.Declarations, report.Constructors, report.Methods,
		report.CRCRatio, report.CRCMatches, report.CRCMismatch)
	if report.TDLibChecked {
		fmt.Printf("tdlib_layer=%d\n", report.TDLibLayer)
	}
	if report.Commit != "" {
		fmt.Printf("commit=%s source=%s\n", report.Commit, report.Source)
	}
	for _, warning := range report.Warnings {
		fmt.Printf("warning: %s\n", warning)
	}
}
