// Copyright (c) Tom Straub (github.com/straubt1) 2025
// SPDX-License-Identifier: MIT

package cmd

import (
	"os"
	"strings"
	"testing"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

// setupEnv mirrors the env setup done by init() and initConfig().
func setupEnv(t *testing.T) {
	t.Helper()
	resetState(t)
	for key, env := range envAliases {
		viper.BindEnv(key, env)
	}
	configureEnv()
}

// unsetEnv removes name for the duration of the test.
func unsetEnv(t *testing.T, name string) {
	t.Helper()
	t.Setenv(name, "")
	os.Unsetenv(name)
}

func TestEnvAliasPrecedence(t *testing.T) {
	for _, key := range []string{"hostname", "organization", "token"} {
		alias := envAliases[key]
		bare := strings.ToUpper(key) // what AutomaticEnv looks up

		t.Run(key+"/alias wins over bare name", func(t *testing.T) {
			setupEnv(t)
			t.Setenv(bare, "bare-value")
			t.Setenv(alias, "alias-value")

			if got := viper.GetString(key); got != "alias-value" {
				t.Errorf("%s=%q with %s and %s set, want alias-value", key, got, bare, alias)
			}
		})

		t.Run(key+"/bare name used when alias unset", func(t *testing.T) {
			setupEnv(t)
			t.Setenv(bare, "bare-value")
			unsetEnv(t, alias)

			if got := viper.GetString(key); got != "bare-value" {
				t.Errorf("%s=%q with only %s set, want bare-value", key, got, bare)
			}
		})

		t.Run(key+"/flag wins over both", func(t *testing.T) {
			setupEnv(t)
			t.Setenv(bare, "bare-value")
			t.Setenv(alias, "alias-value")
			fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
			fs.String(key, "", "")
			fs.Set(key, "flag-value")
			viper.BindPFlags(fs)

			if got := viper.GetString(key); got != "flag-value" {
				t.Errorf("%s=%q with flag set, want flag-value", key, got)
			}
		})
	}
}

// Docker sets HOSTNAME in every container; a profile hostname must still apply.
func TestEnvAliasPrecedence_ProfileWinsOverBareHostname(t *testing.T) {
	setupEnv(t)
	t.Setenv("HOSTNAME", "container-id")
	unsetEnv(t, "TFE_HOSTNAME")
	path := writeConfig(t, `
profile "default" {
  hostname     = "profile.co"
  organization = "profile-org"
  token        = "profile-tok"
}
`)
	viper.SetConfigFile(path)
	viper.ReadInConfig()

	if err := resolveProfile(); err != nil {
		t.Fatalf("resolveProfile() error = %v", err)
	}
	if got := viper.GetString("hostname"); got != "profile.co" {
		t.Errorf("hostname=%q, want profile.co", got)
	}
}
