package main

import (
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/julienhmmt/helmdownloader/pkg/config"
)

func TestConfigFlagsLoad(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	data := "compression: zstd\nretries: 5\nregistry_prefix: from.config\nresume: true\n"
	if err := os.WriteFile(cfgPath, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	base, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	base.TempDir = dir
	base.LogFile = defaultLogFile

	tests := []struct {
		name string
		args []string
		want func(*config.Config)
	}{
		{name: "no flag keeps config", want: func(*config.Config) {}},
		{
			name: "flags win over config",
			args: []string{"-compression", "gzip", "-retries", "0", "-registry-prefix", "from.flag", "-output", "out"},
			want: func(c *config.Config) {
				c.Compression, c.Retries, c.RegistryPrefix, c.OutputDir = "gzip", 0, "from.flag", "out"
			},
		},
		{
			name: "repeatable and logging flags",
			args: []string{"-values", "a.yaml", "-values", "b.yaml", "-set", "k=v", "-v"},
			want: func(c *config.Config) {
				c.ValuesFiles, c.SetValues = []string{"a.yaml", "b.yaml"}, []string{"k=v"}
				c.Verbose, c.LogLevel = true, "debug"
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs := flag.NewFlagSet("test", flag.ContinueOnError)
			f := addConfigFlags(fs)
			args := append([]string{"-config", cfgPath, "-temp-dir", dir}, tt.args...)
			if err := fs.Parse(args); err != nil {
				t.Fatal(err)
			}
			got, err := f.load()
			if err != nil {
				t.Fatal(err)
			}
			want := base
			tt.want(&want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("load() = %+v, want %+v", got, want)
			}
		})
	}
}
