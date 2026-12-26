FROM node:22-bookworm-slim@sha256:c88745c2d38bc82ba20d2bdfdb18423b1d2b8968dbcfc6dbae140044ed14b31e AS web
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml ./
RUN corepack enable && corepack install
RUN corepack pnpm install --frozen-lockfile
COPY contracts /src/contracts
# The knowledge base preview reads the help center's HTML allowlist.
COPY server/internal/kbhtml /src/server/internal/kbhtml
COPY web ./
COPY server/internal/webui/static /src/server/internal/webui/static
# Only the Vite build: the e2e job runs the API drift and type checks on the same commit, and here
# they competed for the runner's cores with the Go stage, the image's long pole.
RUN corepack pnpm build:web

# Alpine only builds the static binary (CGO_ENABLED=0). Its pull is 75 MB against 302 MB for
# bookworm, whose pull took about 25 seconds in CI while the Go stage waited for it.
FROM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS go-modules
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

# The dependency packages the binary imports, listed from the source. Only this list reaches the
# dependency compile below, so a commit that keeps the imports reuses that layer from CI's cache
# (docs/internals/performance.md, CI phase budget).
FROM go-modules AS go-deps
COPY server ./server
RUN CGO_ENABLED=0 go list -e -deps -f '{{if and .Module (not .Module.Main)}}{{.ImportPath}}{{end}}' ./server/cmd/collie > /deps.txt

FROM go-modules AS go
COPY --from=go-deps /deps.txt /deps.txt
# Compile every dependency while the web stage builds; the final build reuses these packages.
RUN CGO_ENABLED=0 go build -trimpath $(cat /deps.txt)
# The documentation search tool embeds the user guides (package docs).
COPY docs/user-guides.go ./docs/
COPY docs/user ./docs/user
COPY server ./server
COPY --from=web /src/server/internal/webui/static/build ./server/internal/webui/static/build
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=${VERSION}" -o /out/collie ./server/cmd/collie

FROM debian:bookworm-slim@sha256:8fc23199a66929a35c183c2592c022cd5a99f07fd512fc0e1b9cee4b7329fe2c
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && rm -rf /var/lib/apt/lists/*
COPY --from=go /out/collie /app/collie
RUN mkdir -p /data/attachments && chown -R 65532:65532 /data
ENV ATTACHMENTS_DIR=/data/attachments
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/app/collie"]
