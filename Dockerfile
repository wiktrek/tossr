# syntax=docker/dockerfile:1

# --- web: the React frontend, built once (it's the same on every platform) ---
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci
COPY web/ ./
RUN npm run build

# --- build: static binary for the target platform (multi-arch via buildx) ---
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=web /web/dist ./web/dist
ARG TARGETOS TARGETARCH TARGETVARIANT VERSION=
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} \
    go build -trimpath -ldflags="-s -w${VERSION:+ -X main.version=$VERSION}" -o /tossr ./cmd/tossr \
 && mkdir /data

# --- runtime: no shell, no package manager, non-root ---
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /tossr /tossr
COPY --from=build --chown=65532:65532 /data /data
ENV TOSSR_DATA=/data
VOLUME ["/data"]
EXPOSE 8080 80 443
USER nonroot:nonroot
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/tossr", "healthcheck"]
ENTRYPOINT ["/tossr"]
