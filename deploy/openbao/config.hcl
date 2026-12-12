# OpenBao server configuration (real mode, task 9.2).
# Data is encrypted at rest; the server starts sealed and must be unsealed after every start.

# Integrated storage (Raft): the recommended backend, also for a single node.
# /openbao/file is the image's data directory, owned by the openbao user; a volume is mounted there.
storage "raft" {
  path    = "/openbao/file"
  node_id = "openbao-1"
}

# HTTP API and UI. No TLS yet: reachable only from this machine and the compose network.
listener "tcp" {
  address     = "0.0.0.0:8200"
  tls_disable = true
}

# Addresses other nodes and clients use to reach this one (required by Raft).
api_addr     = "http://openbao:8200"
cluster_addr = "https://openbao:8201"

# Web UI on http://localhost:8200/ui
ui = true

# Audit log: one JSON line per request and response, secret values replaced by HMACs.
# OpenBao only allows audit devices in the config file, not through the API.
# Written to stdout, so it ends up in "docker logs" (rotated by the compose logging options).
# Fail-closed: if no audit device can write, OpenBao refuses requests rather than serving them unlogged.
audit "file" "stdout" {
  options {
    file_path = "stdout"
  }
}
