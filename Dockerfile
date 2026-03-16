FROM golang:1.22-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/airgradient-influx .

FROM alpine:3.20

RUN adduser -D -H -u 10001 appuser

COPY --from=build /out/airgradient-influx /airgradient-influx

USER appuser

ENTRYPOINT ["/airgradient-influx"]
