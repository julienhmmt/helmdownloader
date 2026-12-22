// Command helmdownloader is a TUI for downloading Helm charts and their
// container images, then bundling them for airgapped infrastructure.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/julienhmmt/helmdownloader/internal/tui"
	"github.com/julienhmmt/helmdownloader/pkg/batch"
	"github.com/julienhmmt/helmdownloader/pkg/bundle"
	"github.com/julienhmmt/helmdownloader/pkg/config"
	"github.com/julienhmmt/helmdownloader/pkg/helm"
	"github.com/julienhmmt/helmdownloader/pkg/log"
	"github.com/julienhmmt/helmdownloader/pkg/version"
)

func main() {
	if len(os.Args) >= 2 {
		switch os.Args[1] {
		case "verify":
			runVerify(os.Args[2:])
			return
		case "diff":
			runDiff(os.Args[2:])
			return
		case "batch":
			runBatch(os.Args[2:])
			return
		case "version", "-version", "--version":
			fmt.Println(version.String())
			return
		}
	}
	shared := addConfigFlags(flag.CommandLine)
	exportImages := flag.String("export-images", "", "write the discovered image list (JSON) to this path after rendering, for security review")
	importImages := flag.String("import-images", "", "read an approved image list (JSON) from this path when entering Review, overriding the discovered set")
	theme := flag.String("theme", "", "TUI theme: auto (default, follow terminal), light, dark, high-contrast, ocean, or matrix")
	flag.Parse()

	cfg, err := shared.load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	if *exportImages != "" {
		cfg.ExportImages = *exportImages
	}
	if *importImages != "" {
		cfg.ImportImages = *importImages
	}
	if *theme != "" {
		cfg.Theme = *theme
	}
	cfg.Theme = config.NormalizeTheme(cfg.Theme)

	if err := bundle.ValidateCompression(cfg.Compression); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	if err := config.ValidateTheme(cfg.Theme); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	logger := createLogger(cfg)

	// Preflight: fail fast with a clear message if helm is missing or broken,
	// rather than surfacing a cryptic error after the user picks a chart.
	if err := helm.New(cfg.HelmBin, cfg.HTTPSProxy, logger).Check(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	if err := tui.Run(cfg, logger); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

// loadConfig loads the config at path. When -config was explicitly passed on
// fs, a missing file is an error (a typo'd path must not silently fall back to
// defaults); otherwise the default-path probe tolerates a missing file.
func loadConfig(fs *flag.FlagSet, path string) (config.Config, error) {
	explicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "config" {
			explicit = true
		}
	})
	if explicit {
		return config.LoadRequired(path)
	}
	return config.Load(path)
}

// resolveWorkDir validates the configured work dir (creating it if needed), or,
// when none is set, resolves a writable base for temporary work dirs — the same
// preflight the interactive path uses, so batch behaves identically. Any
// fallback warning is printed to stderr; the updated copy is returned.
func resolveWorkDir(cfg config.Config) (config.Config, error) {
	if cfg.WorkDir != "" {
		if err := config.EnsureWritableDir(cfg.WorkDir); err != nil {
			return cfg, fmt.Errorf("work dir is not usable: %w", err)
		}
		return cfg, nil
	}
	resolvedTemp, warn, err := config.FindWritableTempDir(cfg.TempDir)
	if err != nil {
		return cfg, err
	}
	if warn != "" {
		fmt.Fprintln(os.Stderr, warn)
	}
	cfg.TempDir = resolvedTemp
	return cfg, nil
}

// runBatch runs the batch subcommand: `helmdownloader batch [flags] <list.yaml>`.
// It downloads every chart in the YAML list headlessly. It takes the same flags
// as the TUI, except those that only make sense with a screen or a single chart
// (-theme, -export-images, -import-images).
func runBatch(args []string) {
	fs := flag.NewFlagSet("batch", flag.ExitOnError)
	shared := addConfigFlags(fs)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage: helmdownloader batch [flags] <charts.yaml>")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	rest := fs.Args()
	if len(rest) != 1 {
		fs.Usage()
		os.Exit(2)
	}

	cfg, err := shared.load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	if err := bundle.ValidateCompression(cfg.Compression); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	// Fail fast before downloading anything: an unwritable output dir would
	// otherwise sink every chart at bundle time, after the pulls are done.
	if err := config.EnsureWritableDir(cfg.OutputDir); err != nil {
		fmt.Fprintf(os.Stderr, "error: output dir is not usable: %v\n", err)
		os.Exit(1)
	}
	logger := createLogger(cfg)

	data, err := os.ReadFile(rest[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: read chart list: %v\n", err)
		os.Exit(1)
	}
	refs, err := batch.ParseList(data)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	// Cancel on Ctrl+C / SIGTERM so in-flight pulls stop and the temp work dir
	// is removed; a second signal kills the process the default way.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := helm.New(cfg.HelmBin, cfg.HTTPSProxy, logger).Check(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	if err := batch.Run(ctx, cfg, logger, refs, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "batch: %v\n", err)
		os.Exit(1)
	}
}

// defaultLogFile is used when neither the -log-file flag nor log_file is set.
const defaultLogFile = "helmdownloader.log"

// resolveLogFile picks the log path: the -log-file flag wins over the config's
// log_file, which wins over the built-in default.
func resolveLogFile(cfgValue, flagValue string) string {
	switch {
	case flagValue != "":
		return flagValue
	case cfgValue != "":
		return cfgValue
	default:
		return defaultLogFile
	}
}

func createLogger(cfg config.Config) *log.Logger {
	// verbose is the primary switch; an explicit log_level: debug in the config
	// also enables logging, so the config-only batch path can turn on logs
	// without a -v flag (info stays gated so default runs write no log file).
	if !cfg.Verbose && cfg.LogLevel != "debug" {
		return log.Discard()
	}
	level := parseLogLevel(cfg.LogLevel)
	// 0o600 so image refs, proxy hosts, and chart names in logs are not world-readable.
	f, err := os.OpenFile(cfg.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: cannot open log file %s: %v\n", cfg.LogFile, err)
		return log.Discard()
	}
	return log.New(f, level)
}

func parseLogLevel(level string) log.Level {
	switch level {
	case "silent":
		return log.LevelSilent
	case "debug":
		return log.LevelDebug
	case "info":
		return log.LevelInfo
	default:
		fmt.Fprintf(os.Stderr, "warning: unknown log level %q, using info\n", level)
		return log.LevelInfo
	}
}

// runVerify runs the verify subcommand: `helmdownloader verify <bundle>`.
func runVerify(args []string) {
	if len(args) != 1 {
		fmt.Fprintf(os.Stderr, "usage: helmdownloader verify <bundle.tar.gz>\n")
		os.Exit(2)
	}
	if err := bundle.Verify(args[0]); err != nil {
		fmt.Fprintf(os.Stderr, "verify: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("ok: %s is intact\n", args[0])
}

// runDiff runs the diff subcommand: `helmdownloader diff <a> <b>`.
func runDiff(args []string) {
	if len(args) != 2 {
		fmt.Fprintf(os.Stderr, "usage: helmdownloader diff <bundle-a> <bundle-b>\n")
		os.Exit(2)
	}
	result, err := bundle.Diff(args[0], args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "diff: %v\n", err)
		os.Exit(1)
	}
	printDiff(result)
}

func printDiff(r bundle.DiffResult) {
	if len(r.Added) == 0 && len(r.Removed) == 0 && len(r.Changed) == 0 {
		fmt.Println("no image differences")
		return
	}
	for _, ref := range r.Added {
		fmt.Printf("+ %s\n", ref)
	}
	for _, ref := range r.Removed {
		fmt.Printf("- %s\n", ref)
	}
	for _, c := range r.Changed {
		fmt.Printf("~ %s\n    %s -> %s\n", c.Ref, digestOrNone(c.FromDigest), digestOrNone(c.ToDigest))
	}
}

func digestOrNone(d string) string {
	if d == "" {
		return "(none)"
	}
	return d
}
