package collector

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/influxdata/influxdb-client-go/v2/api/write"
)

func TestBuildPointMapsFieldsAndTags(t *testing.T) {
	timestamp := time.Date(2026, 3, 16, 18, 0, 0, 0, time.UTC)
	payload := map[string]any{
		"pm02":     json.Number("7.67"),
		"wifi":     json.Number("-67"),
		"serialno": "a123aaac4",
		"firmware": "3.6.2",
		"model":    "O-1PST",
		"boot":     json.Number("362"),
	}

	tags, fields, err := splitPayload("http://192.168.1.138/measures/current", payload)
	if err != nil {
		t.Fatalf("splitPayload returned error: %v", err)
	}

	points, err := buildPoints("airgradient_open_air", timestamp, tags, fields)
	if err != nil {
		t.Fatalf("buildPoints returned error: %v", err)
	}

	point := findPoint(t, points, "pm02")

	if got := point.Name(); got != "µg/m³" {
		t.Fatalf("unexpected measurement name: %s", got)
	}

	gotTags := map[string]string{}
	for _, tag := range point.TagList() {
		gotTags[tag.Key] = tag.Value
	}

	gotFields := map[string]any{}
	for _, field := range point.FieldList() {
		gotFields[field.Key] = field.Value
	}

	if gotTags["device_host"] != "192.168.1.138" {
		t.Fatalf("unexpected device_host tag: %#v", gotTags["device_host"])
	}
	if gotTags["device_url"] != "http://192.168.1.138/measures/current" {
		t.Fatalf("unexpected device_url tag: %#v", gotTags["device_url"])
	}
	if gotTags["source"] != "airgradient_open_air" {
		t.Fatalf("unexpected source tag: %#v", gotTags["source"])
	}
	if gotTags["metric"] != "pm02" {
		t.Fatalf("unexpected metric tag: %#v", gotTags["metric"])
	}
	if gotTags["device_class"] != "pm25" {
		t.Fatalf("unexpected device_class tag: %#v", gotTags["device_class"])
	}
	if gotTags["serialno"] != "a123aaac4" {
		t.Fatalf("unexpected serialno tag: %#v", gotTags["serialno"])
	}
	if gotTags["firmware"] != "3.6.2" {
		t.Fatalf("unexpected firmware tag: %#v", gotTags["firmware"])
	}
	if gotTags["model"] != "O-1PST" {
		t.Fatalf("unexpected model tag: %#v", gotTags["model"])
	}
	if gotFields["value"] != float64(7.67) {
		t.Fatalf("unexpected value field: %#v", gotFields["value"])
	}
}

func TestSplitPayloadRejectsEmptyFieldSet(t *testing.T) {
	payload := map[string]any{
		"serialno": "a123aaac4",
		"firmware": "3.6.2",
		"model":    "O-1PST",
	}

	if _, _, err := splitPayload("http://device/measures/current", payload); err == nil {
		t.Fatal("expected error for payload without fields")
	}
}

func TestBuildPointRejectsEmptyFieldSet(t *testing.T) {
	if _, err := buildPoints("airgradient_open_air", time.Now(), map[string]string{"device_url": "http://device"}, nil); err == nil {
		t.Fatal("expected error for payload without fields")
	}
}

func TestStatsSnapshotAggregatesPerDevice(t *testing.T) {
	stats := newStatsCollector()

	stats.recordSuccess("http://device-a/measures/current", 100*time.Millisecond)
	stats.recordSuccess("http://device-a/measures/current", 300*time.Millisecond)
	stats.recordFailure("http://device-a/measures/current", 1500*time.Millisecond, timeoutError{})
	stats.recordFailure("http://device-a/measures/current", 10*time.Millisecond, errors.New("decode failed"))

	snapshots := stats.snapshot()
	if len(snapshots) != 1 {
		t.Fatalf("expected 1 snapshot, got %d", len(snapshots))
	}

	snapshot := snapshots[0]
	if snapshot.Attempts != 4 {
		t.Fatalf("unexpected attempts: %d", snapshot.Attempts)
	}
	if snapshot.Successes != 2 {
		t.Fatalf("unexpected successes: %d", snapshot.Successes)
	}
	if snapshot.Timeouts != 1 {
		t.Fatalf("unexpected timeouts: %d", snapshot.Timeouts)
	}
	if snapshot.Errors != 1 {
		t.Fatalf("unexpected errors: %d", snapshot.Errors)
	}
	if snapshot.AverageResponse != 200*time.Millisecond {
		t.Fatalf("unexpected average response: %s", snapshot.AverageResponse)
	}
	if snapshot.MinResponse != 100*time.Millisecond {
		t.Fatalf("unexpected min response: %s", snapshot.MinResponse)
	}
	if snapshot.MaxResponse != 300*time.Millisecond {
		t.Fatalf("unexpected max response: %s", snapshot.MaxResponse)
	}
	if snapshot.LastError != "decode failed" {
		t.Fatalf("unexpected last error: %q", snapshot.LastError)
	}
}

func TestIsTimeoutError(t *testing.T) {
	if !isTimeoutError(timeoutError{}) {
		t.Fatal("expected timeoutError to classify as timeout")
	}
	if isTimeoutError(errors.New("plain error")) {
		t.Fatal("did not expect plain error to classify as timeout")
	}
}

func TestNormalizeValueConvertsJSONNumbersToFloat64(t *testing.T) {
	tests := []struct {
		name  string
		input any
		want  float64
	}{
		{name: "integer-looking number", input: json.Number("42"), want: 42},
		{name: "decimal number", input: json.Number("42.5"), want: 42.5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := normalizeValue(tt.input)
			if !ok {
				t.Fatal("expected value to be accepted")
			}
			if got != tt.want {
				t.Fatalf("normalizeValue() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestNormalizeMetricMetaAppendsKnownUnits(t *testing.T) {
	tests := []struct {
		input string
		want  metricMeta
	}{
		{input: "pm02", want: metricMeta{Measurement: "µg/m³", DeviceClass: "pm25"}},
		{input: "rhumCompensated", want: metricMeta{Measurement: "%", DeviceClass: "humidity"}},
		{input: "wifi", want: metricMeta{Measurement: "dBm", DeviceClass: "signal_strength"}},
		{input: "unknownMetric", want: metricMeta{Measurement: "value"}},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := normalizeMetricMeta(tt.input); got != tt.want {
				t.Fatalf("normalizeMetricMeta() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestAdvancePollTime(t *testing.T) {
	base := time.Date(2026, 3, 16, 18, 0, 0, 0, time.UTC)
	interval := 2 * time.Second

	tests := []struct {
		name string
		now  time.Time
		want time.Time
	}{
		{
			name: "normal next slot",
			now:  base.Add(1500 * time.Millisecond),
			want: base.Add(2 * time.Second),
		},
		{
			name: "skip missed slot after overrun",
			now:  base.Add(2500 * time.Millisecond),
			want: base.Add(4 * time.Second),
		},
		{
			name: "skip multiple missed slots",
			now:  base.Add(6500 * time.Millisecond),
			want: base.Add(8 * time.Second),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := advancePollTime(base, interval, tt.now)
			if !got.Equal(tt.want) {
				t.Fatalf("advancePollTime() = %s, want %s", got, tt.want)
			}
		})
	}
}

type timeoutError struct{}

func (timeoutError) Error() string   { return "timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func findPoint(t *testing.T, points []*write.Point, metric string) *write.Point {
	t.Helper()

	for _, point := range points {
		for _, tag := range point.TagList() {
			if tag.Key == "metric" && tag.Value == metric {
				return point
			}
		}
	}

	t.Fatalf("point for metric %q not found", metric)
	return nil
}
