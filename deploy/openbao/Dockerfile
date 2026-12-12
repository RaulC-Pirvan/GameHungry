# OpenBao with the AWS secrets engine plugin baked in (task 9.7). Since OpenBao 2.x the cloud
# engines are separate plugins; shipping it in the image means no download at startup
# (OpenBao starts offline) and both parts are pinned by digest.

# The plugin's official image: a single static Go binary in an empty (scratch) image.
FROM ghcr.io/openbao/openbao-plugin-secrets-aws:v0.3.3@sha256:d930da29a004415c489c4d242a1985d211ca8b507887e35aa097719d95f6e574 AS aws-plugin

FROM openbao/openbao:2.7.3@sha256:ba4b133eb9586630024e71a617e66f37f29cc3534cdd46a6233e098ceded8dc9

# Owned by root, read and execute only: OpenBao (user openbao) can run the plugin, never change it.
COPY --from=aws-plugin --chown=root:root --chmod=0555 /openbao-plugin-secrets-aws /openbao/plugins/openbao-plugin-secrets-aws
