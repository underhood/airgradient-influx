package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	defaultMeasurement  = "airgradient_open_air"
	defaultPollInterval = time.Second
	defaultHTTPTimeout  = 900 * time.Millisecond
	defaultWriteTimeout = 5 * time.Second
)

type Config struct {
	DeviceURLs         []string
	InfluxURL          string
	InfluxToken        string
	InfluxOrg          string
	InfluxBucket       string
	InfluxMeasurement  string
	PollInterval       time.Duration
	HTTPTimeout        time.Duration
	InfluxWriteTimeout time.Duration
}

func LoadFromEnv(requireInflux bool) (Config, error) {
	pollInterval, err := getDuration("POLL_INTERVAL", defaultPollInterval)
	if err != nil {
		return Config{}, err
	}

	httpTimeout, err := getDuration("HTTP_TIMEOUT", defaultHTTPTimeout)
	if err != nil {
		return Config{}, err
	}

	writeTimeout, err := getDuration("INFLUX_WRITE_TIMEOUT", defaultWriteTimeout)
	if err != nil {
		return Config{}, err
	}

	cfg := Config{
		InfluxMeasurement:  getEnvOrDefault("INFLUX_MEASUREMENT", defaultMeasurement),
		PollInterval:       pollInterval,
		HTTPTimeout:        httpTimeout,
		InfluxWriteTimeout: writeTimeout,
		InfluxURL:          strings.TrimSpace(os.Getenv("INFLUX_URL")),
		InfluxToken:        strings.TrimSpace(os.Getenv("INFLUX_TOKEN")),
		InfluxOrg:          strings.TrimSpace(os.Getenv("INFLUX_ORG")),
		InfluxBucket:       strings.TrimSpace(os.Getenv("INFLUX_BUCKET")),
	}

	deviceURLs, err := parseDeviceURLs(os.Getenv("AIRGRADIENT_DEVICE_URLS"))
	if err != nil {
		return Config{}, err
	}
	cfg.DeviceURLs = deviceURLs

	if err := cfg.validate(requireInflux); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func (c Config) validate(requireInflux bool) error {
	var errs []error

	if len(c.DeviceURLs) == 0 {
		errs = append(errs, errors.New("AIRGRADIENT_DEVICE_URLS must contain at least one URL"))
	}

	if requireInflux {
		if c.InfluxURL == "" {
			errs = append(errs, errors.New("INFLUX_URL is required"))
		} else if _, err := url.ParseRequestURI(c.InfluxURL); err != nil {
			errs = append(errs, fmt.Errorf("INFLUX_URL is invalid: %w", err))
		}

		if c.InfluxToken == "" {
			errs = append(errs, errors.New("INFLUX_TOKEN is required"))
		}
		if c.InfluxOrg == "" {
			errs = append(errs, errors.New("INFLUX_ORG is required"))
		}
		if c.InfluxBucket == "" {
			errs = append(errs, errors.New("INFLUX_BUCKET is required"))
		}
	} else if c.InfluxURL != "" {
		if _, err := url.ParseRequestURI(c.InfluxURL); err != nil {
			errs = append(errs, fmt.Errorf("INFLUX_URL is invalid: %w", err))
		}
	}
	if c.InfluxMeasurement == "" {
		errs = append(errs, errors.New("INFLUX_MEASUREMENT must not be empty"))
	}
	if c.PollInterval <= 0 {
		errs = append(errs, errors.New("POLL_INTERVAL must be greater than zero"))
	}
	if c.HTTPTimeout <= 0 {
		errs = append(errs, errors.New("HTTP_TIMEOUT must be greater than zero"))
	}
	if c.InfluxWriteTimeout <= 0 {
		errs = append(errs, errors.New("INFLUX_WRITE_TIMEOUT must be greater than zero"))
	}
	if c.HTTPTimeout >= c.PollInterval {
		errs = append(errs, errors.New("HTTP_TIMEOUT must be smaller than POLL_INTERVAL"))
	}

	return errors.Join(errs...)
}

func parseDeviceURLs(raw string) ([]string, error) {
	parts := strings.Split(raw, ",")
	urls := make([]string, 0, len(parts))

	for _, part := range parts {
		value := strings.TrimSpace(part)
		if value == "" {
			continue
		}
		if _, err := url.ParseRequestURI(value); err != nil {
			return nil, fmt.Errorf("invalid device URL %q: %w", value, err)
		}
		urls = append(urls, value)
	}

	return urls, nil
}

func getEnvOrDefault(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func getDuration(key string, fallback time.Duration) (time.Duration, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}

	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be a valid duration: %w", key, err)
	}

	return parsed, nil
}
