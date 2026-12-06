# Infrastructure (Terraform)

- `modules/site/` – S3 buckets for the static site and media. Reusable.
- `envs/local/` – the site module created in Floci (local AWS emulator).
- `envs/prod/` – the site module on real AWS, plus CloudFront (phase 14).

Run Terraform from an environment folder:

    cd infra/envs/local
    terraform init
    terraform plan
    terraform apply

## CI builds: Docker-in-Docker

Jenkins runs build steps in containers through a separate `docker:dind` daemon,
not the host's Docker socket.

- Why: build containers can't see or stop the local stack (app, Floci); separate
  image cache; TLS between Jenkins and the daemon.
- Trade-off: the dind container runs `privileged`. It isolates builds from the
  local stack, but it is not a hard security boundary. Acceptable here: Jenkins is
  local-only and runs only this repository's pipelines.
- Rejected: mounting /var/run/docker.sock, which gives every pipeline root-level
  control of the host.