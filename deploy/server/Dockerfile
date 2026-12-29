# =============================================================================
# Stage 0: 新版站长后台（与仓库同一版源码现场构建）
# apps/webmaster-admin/next 不入库；缺了它 /admin/ 会悄悄退回旧版后台，也就没有「花花画布」运维页
# =============================================================================
FROM node:22.19-alpine AS admin-builder
WORKDIR /src
COPY packages/huahua-ui/ ./packages/huahua-ui/
COPY apps/webmaster-admin-ui/ ./apps/webmaster-admin-ui/
RUN cd apps/webmaster-admin-ui && npm ci --no-audit --no-fund && npm run build

# =============================================================================
# Stage 1: Prepare & verify Workspace Web, Config & Yingce Core Plugins bundle
# =============================================================================
FROM alpine:3.20 AS web-stage
WORKDIR /web
COPY apps/workspace-web/ /web/ui/
COPY apps/website/ /web/website/
COPY apps/webmaster-admin/ /web/admin/
RUN rm -rf /web/admin/next
COPY --from=admin-builder /src/apps/webmaster-admin/next/ /web/admin/next/
COPY config/ /web/config/
COPY plugins/yingce-core/ /web/plugins/yingce-core/
COPY plugins/huahua-canvas-packages/*.yingce-plugin /web/canvas-plugins/
RUN rm -f /web/canvas-plugins/official-payment-*.yingce-plugin && \
    test "$(ls /web/canvas-plugins | wc -l)" -ge 100 && \
    rm -rf /web/ui/m12_boot_cat.js /web/ui/m12_studio_ui.css /web/ui/splash-preview.html && \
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
    test -f /web/admin/next/index.html && \
    test -f /web/admin/app.js && \
    test -f /web/admin/styles.css && \
    test -f /web/config/source-links.json && \
    test -f /web/plugins/yingce-core/openai-images/manifest.json && \
    test -f /web/plugins/yingce-core/a6api-seedance-video/manifest.json && \
    test "$(find /web/plugins/yingce-core -maxdepth 2 -name manifest.json | wc -l)" -ge 16 && \
    test -f /web/ui/yingce-canvas/index.html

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
# Stage 3: 花花画布引擎（纯 Go，静态编译）
# =============================================================================
FROM golang:1.25-alpine AS canvas-engine-builder
WORKDIR /src
COPY services/yingce-engine/go.mod services/yingce-engine/go.sum ./
# go.mod 里有指向 third_party 的本地 replace，下载依赖时就要用到
COPY services/yingce-engine/third_party ./third_party
RUN go mod download
COPY services/yingce-engine/ ./
COPY third_party/open-ai-canvas/VERSION /tmp/VERSION
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w -X yingce/backend/internal/buildinfo.Version=$(tr -d '\r\n' </tmp/VERSION)-huahua" \
    -o /out/yingce-engine ./cmd/server

# =============================================================================
# Stage 4: 画布 Agent 运行时依赖（Node）
# =============================================================================
FROM node:22.19-alpine AS canvas-agent-deps
WORKDIR /agent
COPY services/yingce-engine/agent-runtime/pi/package.json services/yingce-engine/agent-runtime/pi/package-lock.json ./
RUN npm ci --omit=dev --ignore-scripts --no-audit --no-fund && \
    find node_modules -type f \( -name '*.map' -o -name '*.d.ts' -o -name '*.d.mts' -o -name '*.d.cts' \) -delete
COPY services/yingce-engine/agent-runtime/pi/agent-runtime.mjs ./

# =============================================================================
# Stage 5: Hardened Production Runtime (non-root user)
# 画布 Agent 需要 Node；ffmpeg 用于抽尾帧、合成成片与转码
# =============================================================================
FROM node:22.19-alpine
RUN apk add --no-cache ca-certificates tzdata wget ffmpeg && \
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
COPY --chown=huahua:huahua --from=canvas-engine-builder /out/yingce-engine /app/tools/yingce-engine/yingce-engine
COPY --chown=huahua:huahua --from=canvas-agent-deps /agent /app/tools/yingce-engine/agent-runtime/pi
# 不带上游支付插件（HC-19，与安装包一致）：充值统一走花花账本，画布里的支付接口已关闭
COPY --chown=huahua:huahua --from=web-stage /web/canvas-plugins/ /app/tools/yingce-engine/plugin-packages/
COPY --chown=huahua:huahua third_party/open-ai-canvas/LICENSE third_party/open-ai-canvas/NOTICE /app/tools/yingce-engine/

ENV TZ=Asia/Shanghai \
    HUAHUA_MODE=server \
    HUAHUA_CUT_AI_RUNTIME=dialog \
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
