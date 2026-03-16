package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadFromEnvParsesConfig(t *testing.T) {
	clearConfigEnv(t)

	t.Setenv("AIRGRADIENT_DEVICE_URLS", "http://192.168.1.138/measures/current,http://192.168.1.139/measures/current")
	t.Setenv("INFLUX_URL", "http://influxdb:8086")
	t.Setenv("INFLUX_TOKEN", "secret")
	t.Setenv("INFLUX_ORG", "org")
	t.Setenv("INFLUX_BUCKET", "bucket")
	t.Setenv("POLL_INTERVAL", "1s")
	t.Setenv("HTTP_TIMEOUT", "900ms")
	t.Setenv("INFLUX_WRITE_TIMEOUT", "5s")

	cfg, err := LoadFromEnv(true)
	if err != nil {
		t.Fatalf("LoadFromEnv returned error: %v", err)
	}

	if len(cfg.DeviceURLs) != 2 {
		t.Fatalf("expected 2 device URLs, got %d", len(cfg.DeviceURLs))
	}
	if cfg.PollInterval.String() != "1s" {
		t.Fatalf("unexpected poll interval: %s", cfg.PollInterval)
	}
	if cfg.HTTPTimeout.String() != "900ms" {
		t.Fatalf("unexpected http timeout: %s", cfg.HTTPTimeout)
	}
}

func TestLoadFromEnvRejectsInvalidDuration(t *testing.T) {
	clearConfigEnv(t)

	t.Setenv("AIRGRADIENT_DEVICE_URLS", "http://192.168.1.138/measures/current")
	t.Setenv("INFLUX_URL", "http://influxdb:8086")
	t.Setenv("INFLUX_TOKEN", "secret")
	t.Setenv("INFLUX_ORG", "org")
	t.Setenv("INFLUX_BUCKET", "bucket")
	t.Setenv("HTTP_TIMEOUT", "not-a-duration")

	if _, err := LoadFromEnv(true); err == nil {
		t.Fatal("expected invalid duration error")
	}
}

func TestLoadDotEnvLoadsValues(t *testing.T) {
	clearConfigEnv(t)

	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	content := strings.Join([]string{
		"# comment",
		"AIRGRADIENT_DEVICE_URLS=http://192.168.1.138/measures/current",
		"INFLUX_URL=http://influxdb:8086",
		"INFLUX_TOKEN=secret",
		"INFLUX_ORG=org",
		"INFLUX_BUCKET=bucket",
		"HTTP_TIMEOUT=900ms",
		"",
	}, "\n")

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	if err := LoadDotEnv(path); err != nil {
		t.Fatalf("LoadDotEnv returned error: %v", err)
	}

	cfg, err := LoadFromEnv(true)
	if err != nil {
		t.Fatalf("LoadFromEnv returned error: %v", err)
	}

	if len(cfg.DeviceURLs) != 1 {
		t.Fatalf("expected 1 device URL, got %d", len(cfg.DeviceURLs))
	}
	if cfg.InfluxToken != "secret" {
		t.Fatalf("unexpected INFLUX_TOKEN: %q", cfg.InfluxToken)
	}
}

func TestLoadDotEnvDoesNotOverrideExistingEnv(t *testing.T) {
	clearConfigEnv(t)

	dir := t.TempDir()
	path := filepath.Join(dir, ".env")

	if err := os.WriteFile(path, []byte("INFLUX_TOKEN=from-file\n"), 0o644); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	t.Setenv("INFLUX_TOKEN", "from-env")

	if err := LoadDotEnv(path); err != nil {
		t.Fatalf("LoadDotEnv returned error: %v", err)
	}

	if got := os.Getenv("INFLUX_TOKEN"); got != "from-env" {
		t.Fatalf("expected existing env to win, got %q", got)
	}
}

func TestLoadFromEnvAllowsMissingInfluxInLogOnlyMode(t *testing.T) {
	clearConfigEnv(t)

	t.Setenv("AIRGRADIENT_DEVICE_URLS", "http://192.168.1.138/measures/current")

	cfg, err := LoadFromEnv(false)
	if err != nil {
		t.Fatalf("LoadFromEnv returned error: %v", err)
	}

	if len(cfg.DeviceURLs) != 1 {
		t.Fatalf("expected 1 device URL, got %d", len(cfg.DeviceURLs))
	}
}

func TestLoadDotEnvRejectsInvalidLine(t *testing.T) {
	clearConfigEnv(t)

	dir := t.TempDir()
	path := filepath.Join(dir, ".env")

	if err := os.WriteFile(path, []byte("NOT_VALID\n"), 0o644); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	if err := LoadDotEnv(path); err == nil {
		t.Fatal("expected invalid .env error")
	}
}

func clearConfigEnv(t *testing.T) {
	t.Helper()

	for _, key := range []string{
		"AIRGRADIENT_DEVICE_URLS",
		"INFLUX_URL",
		"INFLUX_TOKEN",
		"INFLUX_ORG",
		"INFLUX_BUCKET",
		"INFLUX_MEASUREMENT",
		"POLL_INTERVAL",
		"HTTP_TIMEOUT",
		"INFLUX_WRITE_TIMEOUT",
	} {
		key := key
		value, exists := os.LookupEnv(key)
		if exists {
			value := value
			t.Cleanup(func() {
				_ = os.Setenv(key, value)
			})
		} else {
			t.Cleanup(func() {
				_ = os.Unsetenv(key)
			})
		}
		_ = os.Unsetenv(key)
	}
}
