package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	influxdb2 "github.com/influxdata/influxdb-client-go/v2"
	"github.com/influxdata/influxdb-client-go/v2/api"
	"github.com/influxdata/influxdb-client-go/v2/api/write"

	"airgradient_influx/internal/config"
)

var tagKeys = map[string]struct{}{
	"serialno": {},
	"firmware": {},
	"model":    {},
}

type Service struct {
	cfg        config.Config
	logger     *slog.Logger
	httpClient *http.Client
	influx     influxdb2.Client
	writer     api.WriteAPIBlocking
	logOnly    bool
	stats      *statsCollector
}

type Options struct {
	LogOnly bool
}

func New(cfg config.Config, logger *slog.Logger, options Options) (*Service, error) {
	httpClient := &http.Client{
		Timeout: cfg.HTTPTimeout,
		Transport: &http.Transport{
			DialContext: (&net.Dialer{
				Timeout: cfg.HTTPTimeout,
			}).DialContext,
			ResponseHeaderTimeout: cfg.HTTPTimeout,
			IdleConnTimeout:       90 * time.Second,
			MaxIdleConns:          16,
			MaxIdleConnsPerHost:   4,
		},
	}

	service := &Service{
		cfg:        cfg,
		logger:     logger,
		httpClient: httpClient,
		logOnly:    options.LogOnly,
		stats:      newStatsCollector(),
	}

	if !options.LogOnly {
		client := influxdb2.NewClient(cfg.InfluxURL, cfg.InfluxToken)
		service.influx = client
		service.writer = client.WriteAPIBlocking(cfg.InfluxOrg, cfg.InfluxBucket)
	}

	return service, nil
}

func (s *Service) Close() {
	if s.influx != nil {
		s.influx.Close()
	}
}

func (s *Service) Run(ctx context.Context) error {
	var wg sync.WaitGroup

	for _, deviceURL := range s.cfg.DeviceURLs {
		wg.Add(1)

		go func(deviceURL string) {
			defer wg.Done()
			s.runDeviceLoop(ctx, deviceURL)
		}(deviceURL)
	}

	<-ctx.Done()
	wg.Wait()

	return nil
}

func (s *Service) runDeviceLoop(ctx context.Context, deviceURL string) {
	logger := s.logger.With("device_url", deviceURL)
	nextPollAt := time.Now()

	for {
		if wait := time.Until(nextPollAt); wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}

		elapsed, err := s.pollAndWrite(ctx, deviceURL)
		if err != nil {
			args := []any{"error", err}
			if s.logOnly {
				args = append(args, "response_time", elapsed)
			}
			logger.Warn("poll failed", args...)
		}

		nextPollAt = advancePollTime(nextPollAt, s.cfg.PollInterval, time.Now())
		if ctx.Err() != nil {
			return
		}
	}
}

func (s *Service) pollAndWrite(ctx context.Context, deviceURL string) (time.Duration, error) {
	start := time.Now()

	payload, err := s.fetchMeasurements(ctx, deviceURL)
	elapsed := time.Since(start)
	if err != nil {
		s.stats.recordFailure(deviceURL, elapsed, err)
		return elapsed, err
	}

	tags, fields, err := splitPayload(deviceURL, payload)
	if err != nil {
		s.stats.recordFailure(deviceURL, elapsed, err)
		return elapsed, err
	}

	if s.logOnly {
		s.stats.recordSuccess(deviceURL, elapsed)
		s.logger.Info("reading", "device_url", deviceURL, "response_time", elapsed, "tags", tags, "fields", fields)
		return elapsed, nil
	}

	point, err := buildPoint(s.cfg.InfluxMeasurement, time.Now().UTC(), tags, fields)
	if err != nil {
		s.stats.recordFailure(deviceURL, elapsed, err)
		return elapsed, err
	}

	writeCtx, cancel := context.WithTimeout(ctx, s.cfg.InfluxWriteTimeout)
	defer cancel()

	if err := s.writer.WritePoint(writeCtx, point); err != nil {
		writeErr := fmt.Errorf("write to influx: %w", err)
		s.stats.recordFailure(deviceURL, elapsed, writeErr)
		return elapsed, writeErr
	}

	s.stats.recordSuccess(deviceURL, elapsed)
	return elapsed, nil
}

func (s *Service) fetchMeasurements(ctx context.Context, deviceURL string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, deviceURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("unexpected status %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}

	var payload map[string]any
	decoder := json.NewDecoder(resp.Body)
	decoder.UseNumber()

	if err := decoder.Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	return payload, nil
}

func buildPoint(measurement string, ts time.Time, tags map[string]string, fields map[string]any) (*write.Point, error) {
	if len(fields) == 0 {
		return nil, fmt.Errorf("point must contain at least one field")
	}

	return influxdb2.NewPoint(measurement, tags, fields, ts), nil
}

func splitPayload(deviceURL string, payload map[string]any) (map[string]string, map[string]any, error) {
	tags := map[string]string{
		"device_url": deviceURL,
	}
	if parsedURL, err := url.Parse(deviceURL); err == nil && parsedURL.Host != "" {
		tags["device_host"] = parsedURL.Host
	}

	fields := make(map[string]any, len(payload))

	for key, value := range payload {
		converted, ok := normalizeValue(value)
		if !ok {
			continue
		}

		if stringValue, isString := converted.(string); isString {
			if _, tag := tagKeys[key]; tag {
				tags[key] = stringValue
				continue
			}
		}

		fields[key] = converted
	}

	if len(fields) == 0 {
		return nil, nil, fmt.Errorf("response from %s contained no usable fields", deviceURL)
	}

	return tags, fields, nil
}

func normalizeValue(value any) (any, bool) {
	switch typed := value.(type) {
	case json.Number:
		if strings.ContainsAny(typed.String(), ".eE") {
			floatValue, err := typed.Float64()
			if err != nil {
				return nil, false
			}
			return floatValue, true
		}

		intValue, err := typed.Int64()
		if err != nil {
			floatValue, floatErr := typed.Float64()
			if floatErr != nil {
				return nil, false
			}
			return floatValue, true
		}

		return intValue, true
	case float64, int64, bool, string:
		return typed, true
	case nil:
		return nil, false
	default:
		return fmt.Sprintf("%v", typed), true
	}
}

type statsCollector struct {
	mu      sync.Mutex
	devices map[string]*deviceStats
}

type deviceStats struct {
	attempts             int
	successes            int
	timeouts             int
	errors               int
	totalSuccessResponse time.Duration
	minSuccessResponse   time.Duration
	maxSuccessResponse   time.Duration
	lastError            string
}

type StatsSnapshot struct {
	DeviceURL       string
	Attempts        int
	Successes       int
	Timeouts        int
	Errors          int
	AverageResponse time.Duration
	MinResponse     time.Duration
	MaxResponse     time.Duration
	LastError       string
}

func newStatsCollector() *statsCollector {
	return &statsCollector{
		devices: make(map[string]*deviceStats),
	}
}

func (s *Service) StatsSnapshot() []StatsSnapshot {
	return s.stats.snapshot()
}

func (c *statsCollector) recordSuccess(deviceURL string, elapsed time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	stats := c.device(deviceURL)
	stats.attempts++
	stats.successes++
	stats.totalSuccessResponse += elapsed
	if stats.minSuccessResponse == 0 || elapsed < stats.minSuccessResponse {
		stats.minSuccessResponse = elapsed
	}
	if elapsed > stats.maxSuccessResponse {
		stats.maxSuccessResponse = elapsed
	}
}

func (c *statsCollector) recordFailure(deviceURL string, elapsed time.Duration, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	stats := c.device(deviceURL)
	stats.attempts++
	stats.lastError = err.Error()
	if isTimeoutError(err) {
		stats.timeouts++
		return
	}
	stats.errors++
}

func (c *statsCollector) snapshot() []StatsSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()

	deviceURLs := make([]string, 0, len(c.devices))
	for deviceURL := range c.devices {
		deviceURLs = append(deviceURLs, deviceURL)
	}
	sort.Strings(deviceURLs)

	snapshots := make([]StatsSnapshot, 0, len(deviceURLs))
	for _, deviceURL := range deviceURLs {
		stats := c.devices[deviceURL]
		average := time.Duration(0)
		if stats.successes > 0 {
			average = stats.totalSuccessResponse / time.Duration(stats.successes)
		}

		snapshots = append(snapshots, StatsSnapshot{
			DeviceURL:       deviceURL,
			Attempts:        stats.attempts,
			Successes:       stats.successes,
			Timeouts:        stats.timeouts,
			Errors:          stats.errors,
			AverageResponse: average,
			MinResponse:     stats.minSuccessResponse,
			MaxResponse:     stats.maxSuccessResponse,
			LastError:       stats.lastError,
		})
	}

	return snapshots
}

func (c *statsCollector) device(deviceURL string) *deviceStats {
	stats, ok := c.devices[deviceURL]
	if !ok {
		stats = &deviceStats{}
		c.devices[deviceURL] = stats
	}
	return stats
}

func isTimeoutError(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func advancePollTime(previous time.Time, interval time.Duration, now time.Time) time.Time {
	next := previous.Add(interval)
	for !next.After(now) {
		next = next.Add(interval)
	}
	return next
}
