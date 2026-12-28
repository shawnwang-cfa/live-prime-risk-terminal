FROM golang:1.24-alpine AS builder

WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
COPY web ./web

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/terminal ./cmd/terminal

FROM alpine:3.21

RUN apk add --no-cache ca-certificates wget && adduser -D -u 10001 deskuser
USER deskuser

COPY --from=builder /out/terminal /usr/local/bin/terminal

ENV TERMINAL_ADDR=":8090"
ENV TERMINAL_POLL_INTERVAL="2.5s"
EXPOSE 8090

HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8090/healthz >/dev/null || exit 1

ENTRYPOINT ["/usr/local/bin/terminal"]
