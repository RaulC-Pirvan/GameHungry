# syntax=docker/dockerfile:1

# ---------- Stage 1: build the binary ----------
FROM golang:1.27.5-alpine3.24@sha256:73ccbb50bd7aee45389a12248d61e76f144a841429551fd6208201b535b09868 AS build

WORKDIR /src

# Dependencies first: this layer is cached until go.mod/go.sum change.
COPY go.mod go.sum ./
RUN go mod download

# Then the source code.
COPY . .

# Static binary: no C libraries needed, so it runs on distroless/static.
# -tags nodynamic: the WebP encoder must not link the optional system libwebp loader (purego),
# which makes the binary dynamic even with CGO_ENABLED=0.
RUN CGO_ENABLED=0 GOOS=linux go build -tags nodynamic -trimpath -ldflags="-s -w" -o /out/blog ./cmd/blog

# Empty mount point for the admin's Git clone (11.10). Distroless has no mkdir, so it is made
# here and copied with its owner: a new named volume starts with the owner of its mount point.
RUN mkdir -p /out/repo

# ---------- Stage 2: minimal runtime image ----------
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab

COPY --from=build /out/blog /blog
COPY --from=build --chown=65532:65532 /out/repo /srv/repo
# Guard: distroless/static has no dynamic loader, so a binary that isn't static fails the
# build here instead of every container start. Exec form: there is no shell to run it with.
RUN ["/blog", "help"]

# Content is never baked into the image: a mounted content/ folder, or the Git clone in /srv/repo.
WORKDIR /srv

USER nonroot:nonroot
EXPOSE 8080

# Exec form: /blog is PID 1 and receives SIGTERM directly (graceful shutdown).
ENTRYPOINT ["/blog"]
# Inside a container 127.0.0.1 is the container itself: listen on all its interfaces, and let
# the published port (127.0.0.1 on the host) and the compose networks decide who reaches it.
CMD ["serve", "-addr", ":8080", "-metrics-addr", ":2112"]