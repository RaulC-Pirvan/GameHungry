# GameHungry

Written versions of my YouTube game reviews, published as a fast, static,
monospace-styled blog. Each review has a 0–10 score, a verdict box with pros
and cons, and the original video embedded.

Built from scratch as a learning and portfolio project, with a strong focus
on DevOps: everything runs in containers, infrastructure is code, and every
change goes through a CI/CD pipeline.

> **Status:** early development. See the roadmap below.

## How it works

- **Content lives in Git.** Each review is a Markdown file with YAML
  frontmatter (title, score, verdict, pros, cons...).
- **A Go binary renders the site.** `blog serve` is a local preview and admin
  dashboard; `blog generate` builds the public site as static HTML.
- **Jenkins publishes it.** A merge to `main` triggers a pipeline that
  generates the site and syncs it to S3 behind CloudFront.
- **Locally, AWS is emulated** with [Floci](https://floci.io), so the whole
  pipeline can run without a cloud account.

## Stack

| Area           | Tool                                   |
|----------------|----------------------------------------|
| Application    | Go (standard library, `html/template`) |
| Content        | Markdown + YAML frontmatter, in Git    |
| Containers     | Docker, Docker Compose                 |
| CI/CD          | Jenkins (configuration as code)        |
| Secrets        | OpenBao                                |
| Infrastructure | Terraform                              |
| Cloud          | AWS S3 + CloudFront                    |
| Local AWS      | Floci                                  |
| Observability  | Prometheus, Loki, Grafana              |

## How to run

_Coming soon._ Prerequisites so far: WSL2 (Ubuntu), Docker, Go, Make.

## Project structure

_Coming soon._

## Roadmap

Planned work is tracked in Jira as one epic per phase, from environment setup
through to production deployment on AWS.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for the branching model and commit
conventions.