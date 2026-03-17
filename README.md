# AirGradient Influx Collector

This polls one or more AirGradient Open Air devices on the local network, reads `/measures/current`, and writes the measurements into InfluxDB.

## Environment

- `AIRGRADIENT_DEVICE_URLS`: Comma-separated full URLs, for example `http://192.168.1.138/measures/current`
- `INFLUX_URL`: InfluxDB base URL
- `INFLUX_TOKEN`: InfluxDB API token
- `INFLUX_ORG`: InfluxDB organization
- `INFLUX_BUCKET`: InfluxDB bucket
- `INFLUX_MEASUREMENT`: Optional source tag value, defaults to `airgradient_open_air`
- `POLL_INTERVAL`: Optional, defaults to `1s`
- `HTTP_TIMEOUT`: Optional, defaults to `900ms`
- `INFLUX_WRITE_TIMEOUT`: Optional, defaults to `5s`

`serialno`, `firmware`, and `model` are stored as tags. Numeric readings are written in a tall schema:

- `_measurement`: the unit, for example `°C`, `%`, `ppm`, `µg/m³`, `/dL`
- `_field`: always `value`
- tags: include `metric`, `device_class`, `device_host`, `device_url`, and `source`

This matches the Home Assistant-style unit-centric layout much more closely than a single wide measurement.

## Run locally

```bash
go run .
```

When you run locally, the app will automatically read a `.env` file from the current directory if it exists.
An example config is available in `.env.example`.

For local debugging without InfluxDB:

```bash
go run . --log-only
```

In `--log-only` mode, the app skips InfluxDB entirely and prints normalized readings to stdout.
Each log line includes the request `response_time`, and on `Ctrl+C` the app prints a per-device summary with attempts, successes, timeouts, errors, and min/avg/max successful response time.

## Run in Docker

```bash
docker build -t airgradient-influx .
docker run --rm \
  -e AIRGRADIENT_DEVICE_URLS=http://192.168.1.138/measures/current \
  -e INFLUX_URL=http://influxdb:8086 \
  -e INFLUX_ORG=your-org \
  -e INFLUX_BUCKET=airgradient \
  -e INFLUX_TOKEN=replace-me \
  airgradient-influx
```
