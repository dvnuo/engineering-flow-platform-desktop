// Builds EFP Desktop from a clean checkout: the Windows executable,
// build/bin/efp-desktop.exe, kept with the build.
//
// The steps are the ones in the README and run the same on a laptop:
//   frontend   npm ci, npm run build      the type check and the bundle (frontend/dist)
//   checks     go vet, go test            the Go tests run a whole conversation against stand-ins
//   package    go tool wails build        embeds the bundle, the icon and the version information
//
// The agent needs Go 1.26 or newer and Node.js 20.19+ or 22.12+ with npm, and
// nothing else: the Wails build tool is pinned in go.mod (its tool line) and
// built from there, and the Windows target is pure Go, so there is no C
// compiler and no Wails to install. A Windows agent is the natural home: the
// tests then run on the system the app is for. A Linux agent works too; the
// executable is cross-compiled and the tests run on Linux.
//
// The job is a "Pipeline script from SCM" job, or a multibranch one, pointing
// at this repository.
//
// What a team sets once, never as build parameters: as Folder Properties on
// the folder holding the job (the Folder Properties plugin), or as environment
// variables on the agent or under Manage Jenkins > System > Global properties:
//   DESKTOP_AGENT_LABEL    the agent label (default windows)
//   DESKTOP_GO_BIN         the folder that holds go, when go is not on the agent's PATH
//   DESKTOP_NODE_BIN       the folder that holds node and npm, when they are not on the agent's PATH
//   DESKTOP_GOPROXY        a Go module proxy, such as an internal Nexus (default: the agent's own setting)
//   DESKTOP_NPM_REGISTRY   an npm registry, such as an internal Nexus proxy (default: the agent's own setting)
//   DESKTOP_PORTAL_URL     the EFP Portal the app talks to until a member names another in Settings,
//                          such as https://portal.example (default: none, and the member types it)
//
// Every Go module in the build, the build tool's included, is pinned in
// go.sum, so the public checksum database is not needed.
//
// Not part of this job: the end-to-end check in tools/smoke, which drives the
// real window and needs a signed-in desktop, and signing the executable.
//
// Not part of this job either: the connectors' tools (jira.exe, aws.zip, ...).
// The app carries none. It downloads each from the EFP Portal when a member
// switches its connector on, so the job that builds the tools publishes their
// Windows builds to the Portal's EFP_DESKTOP_TOOLS_DIR (the Portal's
// docs/OPERATIONS_GUIDE.md says what goes there), and a new build of a tool
// reaches every PC without a new build of this app.

// The Portal's address is compiled in. Only a plain web address is taken, so
// that nothing else can ride on the command line.
def portalFlag() {
  def address = (env.DESKTOP_PORTAL_URL ?: '').trim()
  if (!address) { return '' }
  if (!(address ==~ /https?:\/\/[A-Za-z0-9.-]+(:[0-9]+)?(\/[A-Za-z0-9._~\/-]*)?/)) {
    error "DESKTOP_PORTAL_URL is not a web address: ${address}"
  }
  return " -ldflags \"-X main.PortalURL=${address}\""
}

// The settings above, as environment for the tools. One that is not set is
// left out, so that the agent's own configuration applies.
def toolchain() {
  def vars = ['CGO_ENABLED=0']
  if (env.DESKTOP_GO_BIN) { vars.add("PATH+GO=${env.DESKTOP_GO_BIN}") }
  if (env.DESKTOP_NODE_BIN) { vars.add("PATH+NODE=${env.DESKTOP_NODE_BIN}") }
  if (env.DESKTOP_GOPROXY) { vars.add("GOPROXY=${env.DESKTOP_GOPROXY}") }
  if (env.DESKTOP_NPM_REGISTRY) { vars.add("NPM_CONFIG_REGISTRY=${env.DESKTOP_NPM_REGISTRY}") }
  return vars
}

// One command, on either kind of agent. On Windows npm is a batch file, and a
// batch file started without call would end the step's own script.
def run(String command) {
  if (isUnix()) {
    sh command
  } else {
    bat "@call ${command}"
  }
}

pipeline {
  // The agent is chosen in the stage below, once the folder's properties are
  // in the environment: a pipeline-level agent would read the label first.
  agent none

  options {
    withFolderProperties()
    timeout(time: 30, unit: 'MINUTES')
    buildDiscarder(logRotator(numToKeepStr: '30', artifactNumToKeepStr: '10'))
  }

  stages {
    stage('EFP Desktop') {
      agent { label "${env.DESKTOP_AGENT_LABEL ?: 'windows'}" }
      stages {
        stage('Toolchain') {
          steps {
            script {
              withEnv(toolchain()) {
                run 'go version'
                run 'node --version'
                run 'npm --version'
              }
            }
          }
        }

        stage('Frontend') {
          steps {
            script {
              withEnv(toolchain()) {
                dir('frontend') {
                  run 'npm ci --no-audit --no-fund'
                  run 'npm run build'
                }
              }
            }
          }
        }

        stage('Checks') {
          steps {
            script {
              withEnv(toolchain()) {
                run 'go vet ./internal/...'
                // The app itself is a Windows program, whatever the agent is.
                withEnv(['GOOS=windows', 'GOARCH=amd64']) {
                  run 'go vet -tags desktop,production .'
                }
                run 'go test ./internal/...'
              }
            }
          }
        }

        stage('Package') {
          steps {
            script {
              withEnv(toolchain()) {
                // -s: the frontend is built above. -m, -nosyncgomod: go.mod and
                // go.sum are used as committed. -skipbindings: the page calls
                // the Go side through window.go and imports no generated code.
                run 'go tool wails build -clean -s -m -nosyncgomod -skipbindings -trimpath -nocolour -platform windows/amd64' + portalFlag()
              }
            }
            archiveArtifacts artifacts: 'build/bin/efp-desktop.exe', fingerprint: true
          }
        }
      }
    }
  }
}
