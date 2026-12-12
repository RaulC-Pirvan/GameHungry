# GameHungry: common commands. Run "make" or "make help" to list them.

# --env-file: ${VAR} in the compose file comes from the root .env (when it exists).
COMPOSE := docker compose $(if $(wildcard .env),--env-file .env) -f deploy/docker-compose.yml
IMAGE   := gamehungry:dev
TF_LOCAL := terraform -chdir=infra/envs/local
AWS_LOCAL := aws --profile floci

.DEFAULT_GOAL := help
.PHONY: help run test cover lint build image image-check up down logs ps generate clean reset-aws tf-init tf-plan tf-apply tf-destroy ruleset registry-ls

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[1m%-12s\033[0m %s\n", $$1, $$2}'

# ---------- Go ----------

run: ## Run the preview server without Docker (http://localhost:8080)
	go run ./cmd/blog serve

test: ## Run all tests
	go test ./...

cover: ## Tests with coverage report (opens in the browser)
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html
	explorer.exe coverage.html || true

lint: ## Check formatting and run go vet
	@test -z "$$(gofmt -l .)" || (echo "Not gofmt-ed:"; gofmt -l .; exit 1)
	go vet ./...

build: ## Build the binary into ./blog
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o blog ./cmd/blog

# ---------- Docker ----------

image: ## Build the Docker image
	docker build -t $(IMAGE) .

image-check: image ## Build the image, then check size and non-root user
	./scripts/check-image.sh $(IMAGE)

up: ## Start the local stack in the background (rebuilds the image)
	$(COMPOSE) up -d --build
	
down: ## Stop and remove the local stack (including the :8081 site and Jenkins)
	$(COMPOSE) --profile site --profile ci down

logs: ## Follow logs (default: app). Other service: make logs s=floci
	$(COMPOSE) logs -f $(or $(s),app)

ps: ## Show running containers and their health
	$(COMPOSE) ps

generate: ## Build the static site into dist/ (in Docker)
	@mkdir -p dist
	$(COMPOSE) run --rm generate

site: generate ## Generate the site and serve dist/ like production (http://localhost:8081)
	$(COMPOSE) --profile site up -d caddy
	@echo "Production-like preview: http://localhost:8081"	

jenkins: ## Start Jenkins (http://localhost:8090), the webhook relay and the registry; first start takes ~1 minute
	$(COMPOSE) --profile ci up -d --build jenkins smee registry
	@echo "Jenkins: http://localhost:8090 (user: admin, password: from .env)"

registry-ls: ## List the image tags in the local registry (localhost:5000)
	@curl -fs http://localhost:5000/v2/gamehungry/tags/list || echo "no gamehungry images yet"

clean: ## Remove build outputs
	rm -rf dist blog coverage.out coverage.html

# ---------- Terraform (local, Floci) ----------

tf-init: ## Terraform init for the local environment
	$(TF_LOCAL) init

tf-plan: ## Show what Terraform would change in Floci
	$(TF_LOCAL) plan

tf-apply: ## Create/update the local buckets in Floci
	$(TF_LOCAL) apply

tf-destroy: ## Delete everything Terraform created in Floci
	$(TF_LOCAL) destroy

publish-local: generate ## Generate the site and sync it to the local bucket in Floci
	@bucket=$$($(TF_LOCAL) output -raw site_bucket_name) && \
	echo "Publishing dist/ to s3://$$bucket (Floci)" && \
	$(AWS_LOCAL) s3 sync dist/ s3://$$bucket/ --delete

publish-local-dry: ## Show what publish-local would upload or delete, without doing it
	@bucket=$$($(TF_LOCAL) output -raw site_bucket_name) && \
	$(AWS_LOCAL) s3 sync dist/ s3://$$bucket/ --delete --dryrun

# ---------- GitHub ----------

RULESET := .github/rulesets/protect-main.json

ruleset: ## Apply the main branch ruleset from Git to GitHub (needs gh with admin rights)
	@id=$$(gh api repos/{owner}/{repo}/rulesets --jq '.[] | select(.name == "protect-main") | .id'); \
	if [ -n "$$id" ]; then \
		gh api --method PUT repos/{owner}/{repo}/rulesets/$$id --input $(RULESET) --jq '"updated ruleset " + .name'; \
	else \
		gh api --method POST repos/{owner}/{repo}/rulesets --input $(RULESET) --jq '"created ruleset " + .name'; \
	fi
