# syntax=docker/dockerfile:1

# smee client: keeps an outgoing connection to a smee.io channel and forwards every
# GitHub webhook it receives to Jenkins. No port is opened to the internet.
# Node LTS, pinned by version and digest.
FROM node:26.15.0-alpine3.24@sha256:5ad993aa6dbdfde1ee44f2e9d3cfba127e9985815965d4269b7ade77b54a8392

# Exact version; --omit=dev skips build-only packages. Cache removed to keep the image small.
RUN npm install --global --omit=dev smee-client@5.0.0 \
 && npm cache clean --force

# The node image ships an unprivileged "node" user (uid 1000).
USER node

# Fail fast if SMEE_URL is empty: without --url, smee would silently create a new random channel.
# exec: smee becomes PID 1 and receives SIGTERM directly.
CMD ["sh", "-c", "test -n \"$SMEE_URL\" || { echo 'SMEE_URL is not set' >&2; exit 1; }; exec smee --url \"$SMEE_URL\" --target \"$SMEE_TARGET\""]
