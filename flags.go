package main

import (
	"flag"
	"fmt"
	"strings"

	"github.com/julienhmmt/helmdownloader/pkg/config"
)

// stringSlice is a flag.Value that accumulates repeated flag occurrences, so
// "-values a.yaml -values b.yaml" yields ["a.yaml", "b.yaml"].
type stringSlice []string

func (s *stringSlice) String() string { return strings.Join(*s, ",") }

func (s *stringSlice) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// configFlags holds the flags shared by the TUI and the batch subcommand.
type configFlags struct {
	fs                                      *flag.FlagSet
	valuesFiles, setValues                  stringSlice
	configPath, outputDir, workDir, tempDir *string
	prefix, platform, compression, proxy    *string
	logLevel, logFile                       *string
	concurrency, retries, minFreeDiskMB     *int
	resume, registryAuth, verbose           *bool
}

// addConfigFlags registers the shared flags on fs. Call load after fs is parsed.
func addConfigFlags(fs *flag.FlagSet) *configFlags {
	f := &configFlags{fs: fs}
	fs.Var(&f.valuesFiles, "values", "extra values file for image discovery (repeatable)")
	fs.Var(&f.setValues, "set", "values override key=value for image discovery (repeatable)")
	f.configPath = fs.String("config", config.DefaultPath(), "path to config file")
	f.outputDir = fs.String("output", "", "override output directory for bundles")
	f.workDir = fs.String("work-dir", "", "override work directory for intermediate files (charts, images)")
	f.tempDir = fs.String("temp-dir", "", "override the parent directory for temporary work dirs (default: system temp dir, e.g. /tmp)")
	f.concurrency = fs.Int("concurrency", 0, "override max parallel image downloads (default 4)")
	f.retries = fs.Int("retries", -1, "override retry attempts per failed image pull (default 2)")
	f.prefix = fs.String("registry-prefix", "", "override the private registry prefix")
	f.platform = fs.String("platform", "", "override the image platform (e.g. linux/amd64)")
	f.resume = fs.Bool("resume", false, "reuse image tarballs already present in a persistent work dir")
	f.registryAuth = fs.Bool("registry-auth", false, "enable authenticated pulls from private registries using the default Docker keychain ($DOCKER_CONFIG or ~/.docker/config.json)")
	f.compression = fs.String("compression", "", "bundle compression: gzip (default) or zstd")
	f.minFreeDiskMB = fs.Int("min-free-mb", -1, "minimum free disk space in MiB before download (0 disables)")
	f.proxy = fs.String("proxy", "", "override proxy URL (e.g. http://proxy.domain.local:3128)")
	f.verbose = fs.Bool("v", false, "enable verbose logging (shortcut for --log-level=debug)")
	f.logLevel = fs.String("log-level", "", "set log level: silent, info, or debug (default: info)")
	f.logFile = fs.String("log-file", "", "path for log output (default: config log_file, else helmdownloader.log)")
	return f
}

// load reads the config file, applies the flags on top of it, and resolves the
// work and log paths.
func (f *configFlags) load() (config.Config, error) {
	cfg, err := loadConfig(f.fs, *f.configPath)
	if err != nil {
		return cfg, fmt.Errorf("failed to load config: %w", err)
	}
	if *f.outputDir != "" {
		cfg.OutputDir = *f.outputDir
	}
	if *f.workDir != "" {
		cfg.WorkDir = *f.workDir
	}
	if *f.tempDir != "" {
		cfg.TempDir = *f.tempDir
	}
	cfg, err = resolveWorkDir(cfg)
	if err != nil {
		return cfg, err
	}
	if *f.concurrency > 0 {
		cfg.Concurrency = *f.concurrency
	}
	if *f.retries >= 0 {
		cfg.Retries = *f.retries
	}
	if *f.prefix != "" {
		cfg.RegistryPrefix = *f.prefix
	}
	if *f.platform != "" {
		cfg.Platform = *f.platform
	}
	if len(f.valuesFiles) > 0 {
		cfg.ValuesFiles = f.valuesFiles
	}
	if len(f.setValues) > 0 {
		cfg.SetValues = f.setValues
	}
	if *f.resume {
		cfg.Resume = true
	}
	if *f.registryAuth {
		cfg.RegistryAuth = true
	}
	if *f.compression != "" {
		cfg.Compression = *f.compression
	}
	if *f.minFreeDiskMB >= 0 {
		cfg.MinFreeDiskMB = *f.minFreeDiskMB
	}
	if *f.proxy != "" {
		cfg.HTTPSProxy = *f.proxy
	}
	if *f.verbose {
		cfg.Verbose = true
		cfg.LogLevel = "debug"
	}
	if *f.logLevel != "" {
		cfg.LogLevel = *f.logLevel
		cfg.Verbose = true
	}
	cfg.LogFile = resolveLogFile(cfg.LogFile, *f.logFile)
	return cfg, nil
}
