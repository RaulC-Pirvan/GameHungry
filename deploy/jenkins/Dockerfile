# syntax=docker/dockerfile:1

# Official Jenkins LTS on Java 21, pinned by version and digest.
FROM jenkins/jenkins:2.580.3-lts-jdk21@sha256:161ec15b027ea80911256552191034bf2aaede1aa39dd06ca1fef60d9b585be5

# Docker CLI only (no daemon): Jenkins talks to the separate docker:dind container over TLS.
# Installed from Docker's official Debian repository.
USER root
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl \
 && install -m 0755 -d /etc/apt/keyrings \
 && curl -fsSL https://download.docker.com/linux/debian/gpg -o /etc/apt/keyrings/docker.asc \
 && chmod a+r /etc/apt/keyrings/docker.asc \
 && echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/debian $(. /etc/os-release && echo "$VERSION_CODENAME") stable" \
    > /etc/apt/sources.list.d/docker.list \
 && apt-get update \
 && apt-get install -y --no-install-recommends docker-ce-cli \
 && rm -rf /var/lib/apt/lists/*
USER jenkins

# Skip the first-run setup wizard: everything will be configured as code (JCasC, task 8.2).
ENV JAVA_OPTS="-Djenkins.install.runSetupWizard=false"

# Install plugins at build time, from the list in Git.
COPY --chown=jenkins:jenkins plugins.txt /usr/share/jenkins/ref/plugins.txt
RUN jenkins-plugin-cli --plugin-file /usr/share/jenkins/ref/plugins.txt

# JCasC: Jenkins configures itself from these YAML files on every start.
COPY --chown=jenkins:jenkins casc/ /var/jenkins_conf/
ENV CASC_JENKINS_CONFIG=/var/jenkins_conf