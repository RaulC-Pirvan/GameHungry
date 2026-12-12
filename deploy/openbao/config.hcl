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
