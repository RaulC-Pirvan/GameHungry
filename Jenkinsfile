// CI pipeline for GameHungry. Runs for every branch and pull request.
// Real stages (lint, test, build, scan) come in task 8.7.
pipeline {
  agent any

  options {
    timestamps()                                   // time on every log line
    timeout(time: 20, unit: 'MINUTES')             // a stuck build fails instead of hanging forever
    disableConcurrentBuilds()                      // one build per branch at a time
    buildDiscarder(logRotator(numToKeepStr: '20')) // keep the last 20 builds per branch
  }

  stages {
    stage('Info') {
      steps {
        echo "Branch: ${env.BRANCH_NAME}"
        echo "Pull request: ${env.CHANGE_ID ?: 'none'}"
        echo "Commit: ${env.GIT_COMMIT}"
      }
    }
  }
}