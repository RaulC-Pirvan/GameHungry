# GameHungry: common commands. Run "make" or "make help" to list them.

# --env-file: ${VAR} in the compose file comes from the root .env (when it exists).
COMPOSE := docker compose $(if $(wildcard .env),--env-file .env) -f deploy/docker-compose.yml
IMAGE   := gamehungry:dev
PROM_IMAGE := prom/prometheus:v3.17.0@sha256:a6f2ddb4d32d78318cb4b13444db5bc15121785be19b74599ae1067a9a20761c
LOKI_IMAGE := grafana/loki:3.7.11@sha256:4c86f2ad5003304c8da84d29da2279b04eb999d716f8089c88e4fa4a44b0781e
ALLOY_IMAGE := grafana/alloy:v1.23.0@sha256:b209f37fad4426ba7ce4bc9911a5b4db3d369502543558845c7d3699fd48fb74
# The app's GitHub token file (11.10): must exist for compose; empty means Publish is off.
PUBLISH_TOKEN_FILE := deploy/secrets/github-publish-token
GRAFANA_PASSWORD_FILE := deploy/secrets/grafana-admin-password
ALERT_WEBHOOK_FILE := deploy/secrets/discord-webhook
# nodynamic: build the WebP encoder without its optional libwebp loader (keeps the binary static).
export GOFLAGS := -tags=nodynamic
TF_LOCAL := terraform -chdir=infra/envs/local
AWS_LOCAL := aws --profile floci
CDN_LOCAL := gamehungry-local-site # comment of the local CloudFront distribution (infra/modules/cdn)

.DEFAULT_GOAL := help
.PHONY: help run test cover lint build image image-check up down logs ps status generate clean reset-aws tf-init tf-plan tf-apply tf-destroy ruleset registry-ls openbao unseal openbao-snapshot openbao-ready openbao-access jenkins-approle aws-engine secret-set admin-password publish-token metrics monitoring grafana-ready alert-webhook-ready alert-webhook alert-test grafana-password grafana-export log-check prom-check prom-reload discord-test deploy-local smoke-local deploys-local rollback-local bao

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[1m%-17s\033[0m %s\n", $$1, $$2}'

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
	@mkdir -p $(dir $(PUBLISH_TOKEN_FILE)) && touch $(PUBLISH_TOKEN_FILE) && chmod 640 $(PUBLISH_TOKEN_FILE)
	$(COMPOSE) up -d --build
	
down: ## Stop and remove the local stack (including the :8081 site, Jenkins, OpenBao, monitoring)
	$(COMPOSE) --profile site --profile ci --profile secrets --profile monitoring down

logs: ## Follow logs (default: app). Other service: make logs s=floci
	$(COMPOSE) logs -f $(or $(s),app)

ps: ## Show running containers and their health
	$(COMPOSE) ps

status: ## Health of the whole stack with the next step for anything not OK (after a PC restart)
	@./scripts/stack-status.sh

generate: image ## Build the static site into dist/ (in Docker, with an image of the current code)
	@mkdir -p dist
	$(COMPOSE) run --rm generate

site: generate ## Generate the site and serve dist/ like production (http://localhost:8081)
	$(COMPOSE) --profile site up -d caddy
	@echo "Production-like preview: http://localhost:8081"	

jenkins: openbao-ready ## Start Jenkins (http://localhost:8090), the webhook relay and the registry; first start takes ~1 minute
	$(COMPOSE) --profile ci up -d --build jenkins smee registry
	@echo "Jenkins: http://localhost:8090 (user: admin, password: secret/jenkins/admin in OpenBao)"

# Jenkins reads its secrets from OpenBao at startup: it needs the AppRole file and an unsealed OpenBao.
openbao-ready:
	@for f in casc-vault.properties openbao-role-id openbao-secret-id; do \
		test -f deploy/jenkins/secrets/$$f || \
		{ echo "missing deploy/jenkins/secrets/$$f: run make jenkins-approle"; exit 1; }; done
	@$(COMPOSE) exec -T openbao bao status >/dev/null 2>&1 || \
		{ echo "OpenBao is not running or sealed: run make openbao && make unseal"; exit 1; }

registry-ls: ## List the image tags in the local registry (localhost:5000)
	@curl -fs http://localhost:5000/v2/gamehungry/tags/list || echo "no gamehungry images yet"

openbao: ## Start OpenBao (http://localhost:8200); it starts sealed, then run make unseal
	$(COMPOSE) --profile secrets up -d --build openbao
	@echo "OpenBao: http://localhost:8200 (sealed after every start: make unseal)"

unseal: ## Unseal OpenBao: asks for unseal keys (hidden input) until enough were given
	@# bao status exits with 2 while sealed; each key is typed at bao's hidden prompt, progress is shown.
	$(COMPOSE) exec openbao sh -c 'while bao status >/dev/null 2>&1; [ $$? -eq 2 ]; do bao operator unseal || exit 1; done'

openbao-snapshot: ## Back up OpenBao (Raft snapshot) into backups/; needs BAO_TOKEN exported
	@# The CLI writes the snapshot inside the container (tmpfs), so it is streamed out with cat.
	@# .part until it succeeds: a failed backup never looks like a good one.
	@mkdir -p backups
	@f=backups/openbao-$$(date +%Y%m%d-%H%M%S).snap; \
	$(COMPOSE) exec -T -e BAO_TOKEN openbao sh -c 'bao operator raft snapshot save /tmp/s.snap && cat /tmp/s.snap' > $$f.part \
	&& mv $$f.part $$f && echo "saved $$f"

jenkins-approle: ## Create or rotate Jenkins' AppRole login (writes its Docker secrets); needs BAO_TOKEN (admin)
	@./scripts/openbao-jenkins-approle.sh

aws-engine: ## Set up OpenBao's AWS engine: 15-minute deploy credentials (after tf-apply); needs BAO_TOKEN
	@./scripts/openbao-aws-engine.sh

secret-set: ## Change one field of a secret, e.g. make secret-set p=jenkins/github f=token (hidden prompt); needs BAO_TOKEN
	@./scripts/openbao-set-secret.sh "$(p)" "$(f)"

admin-password: image ## Set the /admin password (hidden prompt): writes its bcrypt hash to .env
	@./scripts/admin-password.sh $(IMAGE)

monitoring: grafana-ready alert-webhook-ready ## Start Prometheus (:9090), Pushgateway (:9091), cAdvisor (:8089), Loki, Alloy (:12345), Grafana (:3000)
	$(COMPOSE) --profile monitoring up -d prometheus pushgateway docker-proxy cadvisor loki alloy grafana
	@echo "Prometheus: http://localhost:9090/targets  cAdvisor: http://localhost:8089"
	@echo "Grafana: http://localhost:3000 (user admin)  Alloy: http://localhost:12345"

# Grafana creates its admin from the password file on its first start: it must not be empty.
grafana-ready:
	@test -s $(GRAFANA_PASSWORD_FILE) || { echo "No Grafana admin password yet: run make grafana-password" >&2; exit 1; }

# Grafana refuses to start with an empty Discord webhook in its contact point.
alert-webhook-ready:
	@test -s $(ALERT_WEBHOOK_FILE) || { echo "No Discord webhook for alerts yet: source scripts/bao-login.sh, then make alert-webhook" >&2; exit 1; }

alert-webhook: ## Copy the Discord webhook from OpenBao for Grafana's alerts (needs BAO_TOKEN), recreate Grafana
	@./scripts/alert-webhook.sh $(ALERT_WEBHOOK_FILE)
	@# A secret is a file bind mount: the new file (new inode) is only seen by a new container.
	$(COMPOSE) --profile monitoring up -d --force-recreate grafana

alert-test: ## Send a test alert through Grafana's Discord contact point
	@./scripts/alert-test.sh $(GRAFANA_PASSWORD_FILE)

grafana-password: ## Set Grafana's admin password (hidden prompt); also updates a running Grafana
	@./scripts/grafana-password.sh $(GRAFANA_PASSWORD_FILE) $(COMPOSE) --profile monitoring

grafana-export: ## Export a dashboard from Grafana into the repo: make grafana-export uid=<uid> out=deploy/grafana/dashboards/<Folder>/<name>.json
	@test -n "$(uid)" -a -n "$(out)" || { echo "usage: make grafana-export uid=<uid> out=deploy/grafana/dashboards/<Folder>/<name>.json" >&2; exit 1; }
	@./scripts/grafana-export.sh $(uid) $(out) $(GRAFANA_PASSWORD_FILE)

log-check: ## Validate deploy/loki/loki.yaml and deploy/alloy/config.alloy (same images as the services)
	docker run --rm -v "$(CURDIR)/deploy/loki:/cfg:ro" $(LOKI_IMAGE) -config.file=/cfg/loki.yaml -verify-config
	docker run --rm --entrypoint /bin/alloy -v "$(CURDIR)/deploy/alloy:/cfg:ro" $(ALLOY_IMAGE) validate /cfg/config.alloy

prom-check: ## Validate deploy/prometheus/prometheus.yml with promtool (same image as the service)
	docker run --rm --entrypoint promtool -v "$(CURDIR)/deploy/prometheus:/cfg:ro" $(PROM_IMAGE) check config /cfg/prometheus.yml

prom-reload: prom-check ## Make Prometheus re-read its config without a restart (SIGHUP)
	$(COMPOSE) --profile monitoring kill -s HUP prometheus

metrics: ## Show the app's own Prometheus metrics (gamehungry_*) from :2112
	@curl -fsS http://127.0.0.1:2112/metrics | grep '^gamehungry_'

publish-token: ## Store the GitHub token the admin publishes with (hidden prompt), restart the app
	@./scripts/publish-token.sh RaulC-Pirvan/GameHungry $(PUBLISH_TOKEN_FILE)
	@# The app reads the token at startup, and a changed secret file is not a config change for compose.
	$(COMPOSE) up -d --force-recreate app

discord-test: ## Send a test message to the Discord webhook stored in OpenBao (secret/jenkins/discord); needs BAO_TOKEN
	@./scripts/discord-test.sh

openbao-access: ## Apply policies from deploy/openbao/policies, userpass and the admin user; needs BAO_TOKEN
	@./scripts/openbao-apply-access.sh

bao: ## Run a bao CLI command in OpenBao, e.g. make bao c="kv list secret" (token: export BAO_TOKEN)
	@# -e BAO_TOKEN without a value passes the variable from your shell, if it is set.
	$(COMPOSE) exec -e BAO_TOKEN openbao bao $(c)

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

publish-local: generate ## Generate the site and sync it to the local bucket in Floci (Cache-Control as in CI)
	@bucket=$$($(TF_LOCAL) output -raw site_bucket_name) && \
	echo "Publishing dist/ to s3://$$bucket (Floci)" && \
	AWS="$(AWS_LOCAL)" ./scripts/s3-publish.sh dist $$bucket && \
	AWS="$(AWS_LOCAL)" ./scripts/cdn-invalidate.sh $(CDN_LOCAL)
	@$(MAKE) --no-print-directory smoke-local

deploy-local: generate ## Like publish-local, with 15-minute credentials from OpenBao; needs BAO_TOKEN
	@bucket=$$($(TF_LOCAL) output -raw site_bucket_name) && \
	echo "Deploying dist/ to s3://$$bucket (Floci)" && \
	./scripts/with-deploy-creds.sh env AWS="aws --endpoint-url http://localhost:4566 --region eu-central-1" \
		sh -c './scripts/s3-publish.sh dist "$$1" && ./scripts/cdn-invalidate.sh "$$2"' _ $$bucket $(CDN_LOCAL)
	@$(MAKE) --no-print-directory smoke-local

smoke-local: ## Smoke test the local CDN in Floci: main pages, feeds and assets must answer as expected
	@./scripts/smoke-test.sh http://localhost:4566 $$($(TF_LOCAL) output -raw cdn_domain_name)

deploys-local: ## Deploy history of the local site (each deploy rewrites index.html): pick a time to roll back to
	@$(AWS_LOCAL) s3api list-object-versions --bucket $$($(TF_LOCAL) output -raw site_bucket_name) \
		--prefix index.html --output text \
		--query 'reverse(sort_by(Versions[?Key==`index.html`], &LastModified))[:15].[LastModified, IsLatest]' \
		| awk '{ print "  " $$1 ($$2 == "True" ? "   <- live now" : "") }'

rollback-local: ## Restore the local site to time T (UTC): make rollback-local T=2026-12-13T08:45:00Z [APPLY=1]; needs BAO_TOKEN
	@test -n "$(T)" || { echo "usage: make rollback-local T=<UTC time from make deploys-local> [APPLY=1]"; exit 1; }
	@bucket=$$($(TF_LOCAL) output -raw site_bucket_name) && \
	./scripts/with-deploy-creds.sh env AWS="aws --endpoint-url http://localhost:4566 --region eu-central-1" \
		sh -c './scripts/s3-restore.sh "$$1" "$$2" $$3 && { [ -z "$$3" ] || ./scripts/cdn-invalidate.sh "$$4"; }' \
		_ $$bucket "$(T)" "$(if $(APPLY),--apply)" $(CDN_LOCAL)
	@$(if $(APPLY),$(MAKE) --no-print-directory smoke-local)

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
