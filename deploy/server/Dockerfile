# =============================================================================
# Stage 1: Prepare & verify Workspace Web, Config & Yingce Core Plugins bundle
# =============================================================================
FROM alpine:3.20 AS web-stage
WORKDIR /web
COPY apps/workspace-web/ /web/ui/
COPY apps/website/ /web/website/
COPY apps/webmaster-admin/ /web/admin/
COPY config/ /web/config/
COPY plugins/yingce-core/ /web/plugins/yingce-core/
RUN rm -rf /web/ui/m12_boot_cat.js /web/ui/m12_studio_ui.css /web/ui/splash-preview.html && \
    test -f /web/ui/index.html && \
    grep -q "<title>花花工具箱</title>" /web/ui/index.html && \
    test -f /web/ui/app.js && \
    test -f /web/ui/app.css && \
    test -f /web/ui/m8.js && \
    test -f /web/ui/m8.css && \
    test -f /web/ui/m10_overseas.js && \
    test -f /web/ui/m10_overseas.css && \
    test -f /web/ui/brand/huahua-about-512.png && \
    test -f /web/ui/brand/huahua.ico && \
    test -f /web/ui/splash/dots.html && \
    test -f /web/ui/splash/assets/dots2.jpg && \
    test -d /web/ui/chunks && \
    test -f /web/website/index.html && \
    test -f /web/website/app.js && \
    test -f /web/website/data.js && \
    test -f /web/website/sandbox.js && \
    test -f /web/website/support-hub.js && \
    test -f /web/website/styles.css && \
    test -f /web/website/assets/brand/huahua-logo-128.png && \
    test -f /web/admin/index.html && \
    test -f /web/admin/app.js && \
    test -f /web/admin/styles.css && \
    test -f /web/config/source-links.json && \
    test -f /web/plugins/yingce-core/openai-images/manifest.json && \
    test -f /web/plugins/yingce-core/a6api-seedance-video/manifest.json && \
    test "$(find /web/plugins/yingce-core -maxdepth 2 -name manifest.json | wc -l)" -ge 16

# =============================================================================
# Stage 2: Build Go Core Engine (--mode server & --mode local dual-capable)
# =============================================================================
FROM golang:1.25-alpine AS go-builder
WORKDIR /src
COPY services/core-engine/go.mod ./
COPY services/core-engine/ ./
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go vet -composites=false ./... && \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /out/core-engine ./cmd/core-engine

# =============================================================================
# Stage 3: Minimal Hardened Production Runtime (non-root user)
# =============================================================================
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata wget && \
    addgroup -S huahua && adduser -S -G huahua huahua && \
    mkdir -p /app/ui /app/website /app/admin /app/config /app/plugins/yingce-core /data && \
    chown -R huahua:huahua /app /data

WORKDIR /app
COPY --chown=huahua:huahua --from=go-builder /out/core-engine /app/core-engine
COPY --chown=huahua:huahua --from=web-stage /web/ui /app/ui
COPY --chown=huahua:huahua --from=web-stage /web/website /app/website
COPY --chown=huahua:huahua --from=web-stage /web/admin /app/admin
COPY --chown=huahua:huahua --from=web-stage /web/config /app/config
COPY --chown=huahua:huahua --from=web-stage /web/plugins/yingce-core /app/plugins/yingce-core

ENV TZ=Asia/Shanghai \
    HUAHUA_MODE=server \
    HUAHUA_ADDR=0.0.0.0:8080 \
    HUAHUA_DATA_DIR=/data \
    HUAHUA_WEB_DIR=/app/ui \
    HUAHUA_WEBSITE_DIR=/app/website \
    HUAHUA_ADMIN_DIR=/app/admin \
    HUAHUA_PLUGINS_DIR=/app/plugins/yingce-core

USER huahua
EXPOSE 8080
VOLUME ["/data"]

HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/api/v1/health || exit 1

ENTRYPOINT ["/app/core-engine"]
CMD ["--mode", "server", "--addr", "0.0.0.0:8080", "--data-dir", "/data", "--web-dir", "/app/ui", "--website-dir", "/app/website", "--admin-dir", "/app/admin", "--plugins-dir", "/app/plugins/yingce-core"]
