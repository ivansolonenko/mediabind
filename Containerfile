# --- 1. front-end, built by Vite and embedded into the binary
FROM docker.io/library/node:24-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web ./
RUN npm run build

# --- 2. static Go binary
# "1-alpine" follows the newest Go 1.x, which has to be at least what go.mod says (go 1.26.0, raised by the SQLite driver).
FROM docker.io/library/golang:1-alpine AS build
WORKDIR /src
ARG VERSION=dev
# go.sum is committed after the one-time "make deps"; the wildcard keeps this line valid before that.
COPY go.mod go.sum* ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY server ./server
COPY web ./web
COPY --from=web /web/dist ./web/dist
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /mediabind ./server
COPY LICENSE ./
COPY scripts ./scripts
RUN --mount=type=cache,target=/go/pkg/mod sh scripts/notices.sh > /THIRD_PARTY_NOTICES.txt

# --- 3. distroless runtime: no shell, no package manager, runs read-only
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /mediabind /app/mediabind
COPY --from=build /src/LICENSE /THIRD_PARTY_NOTICES.txt /app/
# The database (SQLite: the link ledger and the account) is kept on its own volume, mounted at DB_DIR.
ENV DATA_DIR=/data DB_DIR=/var/lib/mediabind LISTEN=:8080
EXPOSE 8080
ENTRYPOINT ["/app/mediabind"]
