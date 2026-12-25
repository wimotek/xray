# ==============================================================================
# Build context: ./xray_web (docker build -t wimotek/xray:web ./xray_web)
# Single Go binary with embedded precompressed Vue 3 frontend assets
# ==============================================================================

# Stage 1: Build Vue 3 frontend static assets with .gz precompression
FROM --platform=$BUILDPLATFORM node:22-slim AS frontend-builder
WORKDIR /build

ENV NODE_OPTIONS="--max-old-space-size=2048"

COPY web/package.json web/package-lock.json* ./
RUN if [ -f package-lock.json ]; then npm ci --no-audit --no-fund; else npm install --no-audit --no-fund; fi

COPY web/index.html web/vite.config.js ./
COPY web/src/ ./src/
RUN npm run build && node -e 'const fs=require("fs"),path=require("path"),zlib=require("zlib");let cnt=0,rawSum=0,gzSum=0;(function walk(d){for(const e of fs.readdirSync(d,{withFileTypes:true})){const p=path.join(d,e.name);if(e.isDirectory())walk(p);else if(/\.(js|mjs|css|html|svg|json)$/i.test(e.name)){const b=fs.readFileSync(p);if(b.length>=512){const g=zlib.gzipSync(b,{level:9});if(g.length<b.length){fs.writeFileSync(p+".gz",g);cnt++;rawSum+=b.length;gzSum+=g.length;}}}}} )("/build/dist");console.log(`==> Precompressed ${cnt} files (.gz): ${(rawSum/1024).toFixed(1)} KB -> ${(gzSum/1024).toFixed(1)} KB`);'

# Stage 2: Compile Go Hub single binary with embedded frontend assets
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS go-builder
ARG TARGETOS=linux
ARG TARGETARCH
ARG APP_VERSION=dev
ARG GIT_COMMIT=none
ARG BUILD_TIME=unknown
ENV GOTOOLCHAIN=local
WORKDIR /src

RUN apk add --no-cache ca-certificates git

COPY go.mod ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN rm -rf internal/webui/dist && mkdir -p internal/webui/dist
COPY --from=frontend-builder /build/dist/ ./internal/webui/dist/

RUN go mod tidy && go mod download
RUN CGO_ENABLED=0 GOOS="${TARGETOS:-linux}" GOARCH="${TARGETARCH:-$(go env GOARCH)}" \
    go build -trimpath -ldflags="-s -w -buildid= -X wimotek/hub-go/internal/version.Version=${APP_VERSION} -X wimotek/hub-go/internal/version.Commit=${GIT_COMMIT} -X wimotek/hub-go/internal/version.BuildTime=${BUILD_TIME}" -o /out/wimotek-hub ./cmd/hub

# Stage 3: Minimal non-root runtime image (~20MB, zero Python)
FROM alpine:3.21 AS runner

LABEL maintainer="Wimotek <i@Wimotek.com>"
LABEL description="Xray-Web Master Control Hub (Single Go Binary + Embedded Vue 3)"

RUN apk add --no-cache ca-certificates tzdata libcap && \
    ln -snf /usr/share/zoneinfo/Asia/Shanghai /etc/localtime && \
    echo Asia/Shanghai > /etc/timezone && \
    addgroup -g 10001 -S appgroup && \
    adduser -u 10001 -S -G appgroup -s /sbin/nologin appuser && \
    mkdir -p /data /data/backups /app/certs && \
    chown -R 10001:10001 /data /app/certs

COPY --from=go-builder --chmod=755 /out/wimotek-hub /usr/local/bin/wimotek-hub
RUN setcap 'cap_net_bind_service=+ep' /usr/local/bin/wimotek-hub && \
    apk del libcap

USER 10001:10001
WORKDIR /app

ENV TZ=Asia/Shanghai \
    DATA_DIR=/data \
    WEB_PORT=8443

EXPOSE 8443
VOLUME ["/data"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD ["/usr/local/bin/wimotek-hub", "--healthcheck"]

ENTRYPOINT ["/usr/local/bin/wimotek-hub"]