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
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/blog ./cmd/blog

# ---------- Stage 2: minimal runtime image ----------
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab

COPY --from=build /out/blog /blog

# Content (reviews) is mounted here at runtime; not baked into the image.
WORKDIR /srv

USER nonroot:nonroot
EXPOSE 8080

# Exec form: /blog is PID 1 and receives SIGTERM directly (graceful shutdown).
ENTRYPOINT ["/blog"]
CMD ["serve"]