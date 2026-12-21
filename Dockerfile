# syntax=docker/dockerfile:1.7
# Cirrus: the web interface built with Node, embedded into one static Go
# binary, run as an unprivileged user on a distroless base.

FROM node:24-alpine AS web
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
COPY api/ /src/api/
RUN mkdir -p /src/internal/webui/dist && pnpm run build

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY migrations/ migrations/
COPY --from=web /src/internal/webui/dist/ internal/webui/dist/
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/cirrus ./cmd/cirrus
# The data directory exists in the image, owned by nonroot, so a new volume
# mounted there starts writable (Docker copies the ownership into it).
RUN mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/cirrus /usr/local/bin/cirrus
COPY --from=build --chown=65532:65532 /out/data /data
COPY LICENSE NOTICE /usr/share/doc/cirrus/
ENV CIRRUS_HTTP_LISTEN=0.0.0.0:8090 \
    CIRRUS_DATA_DIR=/data
VOLUME /data
EXPOSE 8090
USER nonroot:nonroot
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s CMD ["/usr/local/bin/cirrus", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/cirrus"]
CMD ["serve"]
