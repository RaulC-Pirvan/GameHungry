# Contributing

How work flows through this repository.

## Branching model: GitHub Flow

- `main` is always deployable. Nobody commits to it directly.
- Every change starts as a branch from an up-to-date `main`.
- Every change lands through a pull request.
- Once CI is in place, a PR can only be merged when the pipeline is green.

## Branch naming

    <type>/KAN-<number>-<short-description>

| Type     | Use for                           | Example                        |
|----------|-----------------------------------|--------------------------------|
| `feat/`  | new functionality                 | `feat/KAN-44-http-server`      |
| `fix/`   | bug fixes                         | `fix/KAN-54-score-validation`  |
| `infra/` | Docker, Terraform, Jenkins, CI/CD | `infra/KAN-82-floci-compose`   |
| `docs/`  | documentation                     | `docs/KAN-35-readme`           |
| `chore/` | maintenance, dependency updates   | `chore/KAN-81-pin-images`      |

The `KAN-xx` key links the branch, commits and PR to the Jira issue.

## Commit messages

Conventional Commits, with the Jira key after the type:

    feat: KAN-44 add /healthz endpoint
    fix: KAN-54 reject scores above 10
    docs: KAN-34 add branching strategy

## Merging

- **Squash merge only.** Each PR becomes one commit on `main`.
- The squash commit message follows the commit convention above.
- Branches are deleted automatically after merge.

## Daily workflow

    git switch main && git pull
    git switch -c feat/KAN-44-http-server
    # work, commit
    git push -u origin feat/KAN-44-http-server
    gh pr create --fill
    # review, squash merge on GitHub, then:
    git switch main && git pull
    git branch -d feat/KAN-44-http-server