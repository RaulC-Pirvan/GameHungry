# Infrastructure (Terraform)

- `modules/site/` – S3 buckets for the static site and media. Reusable.
- `envs/local/` – the site module created in Floci (local AWS emulator).
- `envs/prod/` – the site module on real AWS, plus CloudFront (phase 14).

Run Terraform from an environment folder:

    cd infra/envs/local
    terraform init
    terraform plan
    terraform apply