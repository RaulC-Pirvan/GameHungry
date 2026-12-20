// CI pipeline for GameHungry. Runs for every branch and pull request.
// Checks run in pinned tool containers; the image is built and scanned on the agent.
// Only main goes further: push the image to the local registry, then publish the site.

// Colored label before each tool's output (ANSI: bold text on a background color).
// Red, yellow and green backgrounds are kept for the final result: failure, unstable, success.
def banner(String text, String style) {
  echo "\u001B[${style}m ${text} \u001B[0m"
}

// Posts the result of a main build (= a deploy) to Discord (task 10.7). Other branches and PRs
// stay quiet: their status is on GitHub. A failed notification never fails the build.
def notifyDiscord(String result) {
  if (env.BRANCH_NAME != 'main') {
    return
  }
  try {
    def look = [
      SUCCESS:  [title: 'Deployed',            color: 0x2ECC71], // green
      UNSTABLE: [title: 'Deployed (unstable)', color: 0xF1C40F], // yellow
      FAILURE:  [title: 'Deploy failed',       color: 0xE74C3C], // red
      ABORTED:  [title: 'Build aborted',       color: 0x95A5A6], // grey
    ][result] ?: [title: result, color: 0x95A5A6]
    def commit = env.GIT_COMMIT ?: 'unknown'
    def shortCommit = commit.length() > 12 ? commit.substring(0, 12) : commit
    // JsonOutput escapes quotes and newlines in the commit subject.
    def payload = groovy.json.JsonOutput.toJson([
      username: 'GameHungry CI',
      embeds: [[
        title: "${look.title}: main #${env.BUILD_NUMBER}".toString(),
        url: env.BUILD_URL,
        color: look.color,
        description: env.COMMIT_SUBJECT ?: '',
        fields: [
          [name: 'Commit', value: "[${shortCommit}](https://github.com/RaulC-Pirvan/GameHungry/commit/${commit})".toString(), inline: true],
          [name: 'Duration', value: currentBuild.durationString.replace(' and counting', ''), inline: true],
        ],
      ]],
    ])
    writeFile file: 'discord.json', text: payload
    // The webhook URL is a secret (anyone with it can post): a Vault credential, read from OpenBao now.
    withCredentials([string(credentialsId: 'discord-webhook', variable: 'DISCORD_WEBHOOK')]) {
      sh 'curl -fsS --max-time 10 -H "Content-Type: application/json" --data @discord.json "$DISCORD_WEBHOOK"'
    }
  } catch (err) {
    echo "Discord notification failed (the build result is unchanged): ${err}"
  }
}

// One style per tool, so its output is easy to find in the log.
// No "def": a script-level binding, visible inside the pipeline block.
STYLE = [
  go:        '1;37;44',  // gofmt, go vet, golangci-lint: white on blue
  test:      '1;30;46',  // go test: black on cyan
  terraform: '1;37;45',  // white on magenta
  gitleaks:  '1;37;100', // white on grey
  trivy:     '1;30;47',  // black on white
  docker:    '1;37;104', // white on bright blue
  publish:   '1;30;106', // black on bright cyan
  promtool:  '1;37;41',  // white on red (Prometheus' color)
  logcheck:  '1;30;43',  // black on yellow (Grafana's color)
]

pipeline {
  agent any

  options {
    skipDefaultCheckout()                          // we check out in our own stage
    ansiColor('xterm')                             // render ANSI color codes instead of printing them
    timestamps()                                   // time on every log line
    timeout(time: 20, unit: 'MINUTES')             // a stuck build fails instead of hanging forever
    disableConcurrentBuilds()                      // one build per branch at a time
    buildDiscarder(logRotator(numToKeepStr: '20')) // keep the last 20 builds per branch
  }

  environment {
    // Tool containers run as uid 1000 with no writable HOME: keep every cache in the workspace.
    CACHE               = "${env.WORKSPACE}/.cache"
    XDG_CACHE_HOME      = "${env.WORKSPACE}/.cache"
    GOCACHE             = "${env.WORKSPACE}/.cache/go-build"
    GOMODCACHE          = "${env.WORKSPACE}/.cache/go-mod"
    GOLANGCI_LINT_CACHE = "${env.WORKSPACE}/.cache/golangci-lint"
    GOFLAGS             = '-modcacherw -tags=nodynamic' // deletable module cache; static WebP encoder (see Dockerfile)
    GOTOOLCHAIN         = 'local'                  // never download another Go version
    CGO_ENABLED         = '0'                      // pure Go: no C compiler in the images
    CHECKPOINT_DISABLE  = '1'                      // Terraform: no version check calls
    REGISTRY            = 'registry:5000'          // local registry, as the dind daemon reaches it
  }

  stages {
    stage('Checkout') {
      steps {
        script {
          // checkout returns the SCM variables; keep the commit for tagging the image.
          def scmVars = checkout scm
          env.GIT_COMMIT = scmVars.GIT_COMMIT
          env.IMAGE_TAG = "gamehungry:${scmVars.GIT_COMMIT.substring(0, 12)}"
          // For the Discord message; read now, the workspace is gone when the build ends.
          env.COMMIT_SUBJECT = sh(returnStdout: true, script: 'git log -1 --pretty=%s').trim()
        }
        echo "Branch: ${env.BRANCH_NAME}, PR: ${env.CHANGE_ID ?: 'none'}, image: ${env.IMAGE_TAG}"
      }
    }

    stage('Checks') {
      parallel {
        stage('Lint') {
          agent {
            docker {
              image 'golangci/golangci-lint:v2.16.0-alpine@sha256:6f57a3cf4ec1cfcfc6d7f17eaf42b139372d760baa4b4ef11323d72d0be28ad5'
              reuseNode true                       // same node and workspace as the pipeline
            }
          }
          steps {
            banner('gofmt', STYLE.go)
            sh '''
              unformatted=$(gofmt -l cmd internal web deploy)
              if [ -n "$unformatted" ]; then
                printf '\\033[1;31mNot gofmt-ed:\\033[0m\\n%s\\n' "$unformatted"
                exit 1
              fi
            '''
            banner('go vet', STYLE.go)
            sh 'go vet ./...'
            banner('golangci-lint', STYLE.go)
            sh 'golangci-lint run --color always --timeout 5m ./...'
          }
        }

        stage('Test') {
          agent {
            docker {
              image 'golang:1.27.5-alpine3.24@sha256:73ccbb50bd7aee45389a12248d61e76f144a841429551fd6208201b535b09868'
              reuseNode true
            }
          }
          steps {
            banner('go test', STYLE.test)
            // pipefail: the step fails when go test fails, not only when the colorizer does.
            sh '''
              set -o pipefail
              go test -covermode=atomic -coverprofile=coverage.out ./... 2>&1 | sh scripts/ci-colorize.sh
            '''
            sh 'go tool cover -func=coverage.out | tail -n 1'   // total coverage in the log
            sh 'go tool cover -html=coverage.out -o coverage.html'
          }
          post {
            always {
              archiveArtifacts artifacts: 'coverage.html', allowEmptyArchive: true
            }
          }
        }

        stage('Terraform') {
          agent {
            docker {
              image 'hashicorp/terraform:1.17.3@sha256:6d6999dfef9c3b8c2e2b34bd13cd8c5f856b17565933d505c62add4893891a0f'
              args '--entrypoint='                 // image entrypoint is terraform; Jenkins needs a shell
              reuseNode true
            }
          }
          steps {
            banner('terraform', STYLE.terraform)
            sh 'terraform fmt -check -recursive -diff infra'
            sh 'terraform -chdir=infra/envs/local init -backend=false -input=false'
            sh 'terraform -chdir=infra/envs/local validate'
          }
        }

        stage('Prometheus config') {
          agent {
            docker {
              image 'prom/prometheus:v3.17.0@sha256:a6f2ddb4d32d78318cb4b13444db5bc15121785be19b74599ae1067a9a20761c'
              args '--entrypoint='                 // entrypoint is prometheus; Jenkins needs a shell
              reuseNode true
            }
          }
          steps {
            banner('promtool', STYLE.promtool)
            // Same Prometheus version as the compose service: a config it can't load never merges.
            sh 'promtool check config deploy/prometheus/prometheus.yml'
          }
        }

        stage('Logging config') {
          steps {
            banner('loki + alloy', STYLE.logcheck)
            // Same images as the compose services. Loki's is distroless (no shell), so it can't be
            // a docker agent: plain docker run, with the workspace path that dind also mounts.
            sh '''
              docker run --rm -v "$WORKSPACE/deploy/loki:/cfg:ro" \
                grafana/loki:3.7.11@sha256:4c86f2ad5003304c8da84d29da2279b04eb999d716f8089c88e4fa4a44b0781e \
                -config.file=/cfg/loki.yaml -verify-config
              docker run --rm --entrypoint /bin/alloy -v "$WORKSPACE/deploy/alloy:/cfg:ro" \
                grafana/alloy:v1.23.0@sha256:b209f37fad4426ba7ce4bc9911a5b4db3d369502543558845c7d3699fd48fb74 \
                validate /cfg/config.alloy
            '''
          }
        }

        stage('Secrets') {
          agent {
            docker {
              image 'zricethezav/gitleaks:v8.30.1@sha256:c00b6bd0aeb3071cbcb79009cb16a60dd9e0a7c60e2be9ab65d25e6bc8abbb7f'
              args '--entrypoint='
              reuseNode true
            }
          }
          steps {
            banner('gitleaks', STYLE.gitleaks)
            // Scans the whole Git history; --redact keeps found secrets out of the log.
            sh 'gitleaks git --redact --no-banner --verbose .'
          }
        }

        stage('Dependencies') {
          agent {
            docker {
              image 'aquasec/trivy:0.77.0@sha256:6c905f47039ccead7e05e9c452b9a880e02d5a410d7eb6b70fa71fd9f7f54a36'
              args '--entrypoint='
              reuseNode true
            }
          }
          steps {
            banner('trivy fs', STYLE.trivy)
            // Known vulnerabilities in go.mod dependencies (and the Go version it declares).
            // trivy has no color without a terminal, so the colorizer marks severities.
            sh '''
              set -o pipefail
              trivy fs --cache-dir "$CACHE/trivy" --scanners vuln \
                --severity HIGH,CRITICAL --ignore-unfixed --exit-code 1 \
                --skip-dirs .cache --skip-dirs '**/.terraform' . 2>&1 | sh scripts/ci-colorize.sh
            '''
          }
        }
      }
    }

    stage('Build image') {
      steps {
        banner('docker build', STYLE.docker)
        // Runs on the agent: the docker CLI talks to the dind daemon.
        sh 'docker build --label org.opencontainers.image.revision="$GIT_COMMIT" -t "$IMAGE_TAG" .'
        sh 'docker save -o image.tar "$IMAGE_TAG"'
      }
    }

    stage('Scan image') {
      agent {
        docker {
          image 'aquasec/trivy:0.77.0@sha256:6c905f47039ccead7e05e9c452b9a880e02d5a410d7eb6b70fa71fd9f7f54a36'
          args '--entrypoint='
          reuseNode true
        }
      }
      steps {
        banner('trivy image', STYLE.trivy)
        // Scans the saved tarball: OS packages of the base image and the Go binary.
        sh '''
          set -o pipefail
          trivy image --input image.tar --cache-dir "$CACHE/trivy" --scanners vuln \
            --severity HIGH,CRITICAL --ignore-unfixed --exit-code 1 2>&1 | sh scripts/ci-colorize.sh
        '''
      }
    }

    stage('Push image') {
      // Only main: a PR build tests a temporary merge commit that never lands as such.
      // Reached only if every check and the image scan passed.
      when { branch 'main' }
      steps {
        banner('docker push', STYLE.docker)
        sh 'docker tag "$IMAGE_TAG" "$REGISTRY/$IMAGE_TAG"'
        sh 'docker push "$REGISTRY/$IMAGE_TAG"'
        // The digest identifies this exact image, even if the tag is ever pushed again.
        // Asked from the registry itself: the local RepoDigests can show a different digest.
        sh '''
          repo=${IMAGE_TAG%%:*}; tag=${IMAGE_TAG#*:}
          digest=$(curl -fsSI \
            -H 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json' \
            "http://$REGISTRY/v2/$repo/manifests/$tag" | tr -d '\\r' | awk 'tolower($1) == "docker-content-digest:" { print $2 }')
          test -n "$digest"
          echo "Pushed $REGISTRY/$repo:$tag ($digest)"
        '''
      }
    }

    stage('Publish') {
      // Only main, and only after every check, the image scan and the push passed.
      // PR builds never get here: their BRANCH_NAME is PR-<n>, even when they target main.
      // disableConcurrentBuilds() runs main builds one at a time, in order: an older build
      // can never publish over a newer one.
      when {
        beforeAgent true
        branch 'main'
      }
      environment {
        SITE_URL    = 'http://localhost:8081'   // public URL for sitemap, RSS, link previews; the real domain in phase 13
        SITE_BUCKET = 'gamehungry-local-site'   // terraform output site_bucket_name (infra/envs/local)
        CDN_NAME    = 'gamehungry-local-site'   // comment of the CloudFront distribution (infra/modules/cdn)
        CDN_ORIGIN  = 'http://floci:4566'       // Floci serves the CDN when the Host header names it; on AWS: https://<domain>, no Host
        PUSHGATEWAY_URL = 'http://pushgateway:9091' // generate pushes its duration and page counts (12.1)
      }
      stages {
        stage('Generate site') {
          steps {
            banner('generate site', STYLE.publish)
            // Built by the image that was just scanned and pushed: what was tested is what gets published.
            // Same flags as "make generate": our UID (cleanWs can delete dist/), read-only container.
            // Host network (the dind container's, on the compose network) to push the run's metrics
            // to the Pushgateway (12.1); if monitoring isn't running that is only a warning.
            sh '''
              mkdir -p dist
              docker run --rm --user "$(id -u):$(id -g)" --read-only --network host \
                -v "$WORKSPACE/content:/srv/content:ro" -v "$WORKSPACE/dist:/srv/dist" \
                "$IMAGE_TAG" generate -base-url "$SITE_URL" -pushgateway "$PUSHGATEWAY_URL"
              echo "Site: $(find dist -type f | wc -l) files, $(du -sh dist | cut -f1)"
            '''
            // Kept with the build: shows what each main build published (and a copy to roll back to).
            sh 'tar -czf site.tar.gz -C dist .'
            archiveArtifacts artifacts: 'site.tar.gz', fingerprint: true
          }
        }

        stage('Deploy') {
          agent {
            docker {
              image 'amazon/aws-cli:2.43.7@sha256:7c55c4b0a46756763006bc78766dcbcbb30f1642f26a5ec73b31af255bff12bd'
              // Entrypoint is aws; Jenkins needs a shell. Host network = the dind container's network,
              // which is on the compose network and resolves "floci" (the default bridge does not).
              args '--entrypoint= --network host'
              reuseNode true
            }
          }
          environment {
            AWS_REGION       = 'eu-central-1'
            AWS_ENDPOINT_URL = 'http://floci:4566' // Floci; removed for the real account (phase 13)
            HOME             = "${env.WORKSPACE}/.cache/aws-home" // the CLI wants a writable HOME for its cache
          }
          steps {
            banner('deploy credentials', STYLE.publish)
            // No key in Jenkins or in this file: OpenBao issues new 15-minute keys for this stage only
            // (AWS engine, role "deploy"; Jenkins logs in with AppRole). Their values are masked in the log.
            withVault(vaultSecrets: [[
              path: 'aws/creds/deploy',
              engineVersion: 1,                    // not KV: read the path as it is, no "data/" inserted
              secretValues: [
                [envVar: 'AWS_ACCESS_KEY_ID',     vaultKey: 'access_key'],
                [envVar: 'AWS_SECRET_ACCESS_KEY', vaultKey: 'secret_key'],
                [envVar: 'AWS_SESSION_TOKEN',     vaultKey: 'session_token'],
              ],
            ]]) {
              // Proves who we are before touching anything: must be the assumed deploy role.
              sh '''
                identity=$(aws sts get-caller-identity --query Arn --output text)
                echo "Deploying as $identity"
                case "$identity" in
                  *:assumed-role/*-deploy/*) ;;
                  *) echo "not the deploy role, refusing to deploy"; exit 1 ;;
                esac
              '''
              banner('s3 sync', STYLE.publish)
              // Assets cached for a year (versioned URLs), pages for 5 minutes; removed pages are deleted.
              sh 'sh scripts/s3-publish.sh dist "$SITE_BUCKET"'
              banner('cloudfront invalidation', STYLE.publish)
              // Drop the CDN's copies of the old pages and wait until every edge did (task 10.4).
              sh 'CALLER_REF="$BUILD_TAG" sh scripts/cdn-invalidate.sh "$CDN_NAME"'
              // The smoke test runs without credentials, so hand it the CDN's host name in a file.
              sh '''
                aws cloudfront list-distributions --output text \
                  --query "DistributionList.Items[?Comment=='$CDN_NAME'].DomainName | [0]" > cdn-domain.txt
              '''
            }
          }
        }

        stage('Smoke test') {
          agent {
            docker {
              image 'curlimages/curl:8.24.0@sha256:7e4453d5b75226300a567e6b7b865d8c0da503d1550bbf5cd57849d69c8d9d4c'
              args '--entrypoint= --network host'  // same reason as Deploy: reach floci:4566
              reuseNode true
            }
          }
          steps {
            banner('smoke test', STYLE.publish)
            // Like a visitor, through the CDN and with no credentials: pages, feeds and assets must
            // answer 200 with the right type and cache, a missing page 404. Any miss fails the build.
            sh 'sh scripts/smoke-test.sh "$CDN_ORIGIN" "$(cat cdn-domain.txt)"'
          }
        }
      }
    }
  }

  // Order Jenkins runs these in: always, then the result blocks, then cleanup.
  post {
    always {
      // Do not fill the dind disk with build images; the registry keeps the pushed ones.
      sh 'docker rmi "$IMAGE_TAG" "$REGISTRY/$IMAGE_TAG" || true'
    }
    // Final result as a colored line at the end of the log, and on Discord for main.
    success  { banner('PIPELINE PASSED', '1;37;42');   notifyDiscord('SUCCESS') }
    unstable { banner('PIPELINE UNSTABLE', '1;30;43'); notifyDiscord('UNSTABLE') }
    failure  { banner('PIPELINE FAILED', '1;37;41');   notifyDiscord('FAILURE') }
    aborted  { notifyDiscord('ABORTED') }
    cleanup {
      cleanWs() // last, after the notification has used the workspace
    }
  }
}
