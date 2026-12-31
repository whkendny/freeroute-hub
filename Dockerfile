# Multi-stage build: compile Go binary in builder, run in minimal distroless image
FROM golang:1.22-alpine AS builder

WORKDIR /src
COPY go.mod ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/freeroute-hub ./cmd/freeroute-hub

# Runtime: distroless static — no shell, no package manager, minimal attack surface
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /out/freeroute-hub /usr/local/bin/freeroute-hub

EXPOSE 20128 20129
USER nonroot:nonroot

ENTRYPOINT ["/usr/local/bin/freeroute-hub"]
CMD ["serve"]
