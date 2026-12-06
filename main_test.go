package main

import "testing"

func TestResolveLogFile(t *testing.T) {
	tests := []struct {
		name      string
		cfgValue  string
		flagValue string
		want      string
	}{
		{name: "both empty falls back to default", want: defaultLogFile},
		{name: "config only", cfgValue: "from-config.log", want: "from-config.log"},
		{name: "flag only", flagValue: "from-flag.log", want: "from-flag.log"},
		{name: "flag wins over config", cfgValue: "from-config.log", flagValue: "from-flag.log", want: "from-flag.log"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveLogFile(tt.cfgValue, tt.flagValue); got != tt.want {
				t.Errorf("resolveLogFile(%q, %q) = %q, want %q", tt.cfgValue, tt.flagValue, got, tt.want)
			}
		})
	}
}
