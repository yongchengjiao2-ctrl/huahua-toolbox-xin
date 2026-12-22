FROM golang:1.26-bookworm AS builder
WORKDIR /build
ENV GOWORK=off
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY main.go stage.go tos.go ./
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /sfx-stage .

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates ffmpeg \
    && rm -rf /var/lib/apt/lists/*
COPY --from=builder /sfx-stage /usr/local/bin/sfx-stage
USER 65532:65532
EXPOSE 8443
ENTRYPOINT ["/usr/local/bin/sfx-stage"]
