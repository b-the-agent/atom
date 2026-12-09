# Stage 1: Build frontend assets
FROM oven/bun:1 AS frontend
WORKDIR /app
COPY package.json bun.lock ./
RUN bun install --frozen-lockfile
COPY vite.config.ts tsconfig.json ./
COPY resources/ ./resources/
COPY uipreview/atom-ui.wasm ./uipreview/
COPY public/ ./public/
RUN bun run build

# Stage 2: Build the atom CLI binaries the server hosts under /cli for installs and self-updates
FROM oven/bun:1 AS cli
WORKDIR /app/packages
COPY packages/sdk/ ./sdk/
COPY packages/cli/ ./cli/
RUN cd sdk && bun install --frozen-lockfile && bun run build
RUN cd cli && bun install --frozen-lockfile && bun run build:release /out/cli

# Stage 3: Build Go server binary (resources/views embedded via go:embed)
FROM golang:1.27-bookworm AS backend
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server .

# Stage 4: Minimal runtime image
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=backend /out/server /app/server
COPY --from=frontend /app/public /app/public
COPY --from=cli /out/cli /app/public/cli
COPY docker-entrypoint.sh /app/docker-entrypoint.sh
RUN chmod +x /app/docker-entrypoint.sh \
    && mkdir -p /app/storage/app/private /app/storage/framework/sessions /app/storage/logs
EXPOSE 8080
ENTRYPOINT ["/app/docker-entrypoint.sh"]
