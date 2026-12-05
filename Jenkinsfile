// Builds EFP Desktop from a clean checkout: the Windows executable,
// build/bin/efp-desktop.exe, kept with the build, and next to it the signed
// statement that makes it an update installed apps take
// (build/bin/efp-desktop.release.json). A build of the release branch whose
// version is new is published as a GitHub release, which is where the EFP
// Portal gets it from.
//
// Where a Mac agent is named (DESKTOP_MAC_AGENT_LABEL), the same checkout is
// then built there for a Mac with Apple silicon: the app, packed as
// build/bin/efp-desktop-darwin-arm64.zip, and its statement,
// build/bin/efp-desktop-darwin-arm64.release.json, signed with the same key
// and published into the same GitHub release. Without that label the job
// builds for Windows alone, as it always did.
//
// The steps are the ones in the README and run the same on a laptop:
//   frontend   npm ci, npm run build      the type check and the bundle (frontend/dist)
//   checks     go vet, go test            the Go tests run a whole conversation against stand-ins
//   package    go tool wails build        embeds the bundle, the icon and the version information
//   release    go run ./tools/release     states which version the executable is, signs that,
//                                         and attaches the two files to the GitHub release v<version>
//
// The agent needs Go 1.26 or newer and Node.js 20.19+ or 22.12+ with npm, and
// nothing else: the Wails build tool is pinned in go.mod (its tool line) and
// built from there, and the Windows target is pure Go, so there is no C
// compiler and no Wails to install. A Windows agent is the natural home: the
// tests then run on the system the app is for. A Linux agent works too; the
// executable is cross-compiled and the tests run on Linux.
//
// The Mac build is made on a Mac and nowhere else: its window is drawn by
// the system's own WebKit through cgo, which needs Apple's compiler and
// headers. The Mac agent needs the same Go and Node.js, and Xcode's command
// line tools (xcode-select --install) for the compiler and for codesign. The
// app is signed ad hoc, which a Mac with Apple silicon needs before it runs
// anything; it carries no Developer ID and is not notarised, so a member
// allows it once in System Settings > Privacy & Security (README, "On a
// Mac").
//
// The job is a "Pipeline script from SCM" job, or a multibranch one, pointing
// at this repository.
//
// What a team sets once, never as build parameters: as Folder Properties on
// the folder holding the job (the Folder Properties plugin), or as environment
// variables on the agent or under Manage Jenkins > System > Global properties:
//   DESKTOP_AGENT_LABEL    the agent label (default windows)
//   DESKTOP_MAC_AGENT_LABEL
//                          the label of a Mac agent (default: none, and no Mac build is made).
//                          DESKTOP_GO_BIN and DESKTOP_NODE_BIN are one agent's folders: with two
//                          agents, have go, node and npm on each agent's PATH instead
//   DESKTOP_GO_BIN         the folder that holds go, when go is not on the agent's PATH
//   DESKTOP_NODE_BIN       the folder that holds node and npm, when they are not on the agent's PATH
//   DESKTOP_GOPROXY        a Go module proxy, such as an internal Nexus (default: the agent's own setting)
//   DESKTOP_NPM_REGISTRY   an npm registry, such as an internal Nexus proxy (default: the agent's own setting)
//   DESKTOP_PORTAL_URL     the EFP Portal the app talks to until a member names another in Settings,
//                          such as https://portal.example (default: none, and the member types it)
//   DESKTOP_UPDATE_PUBLIC_KEY
//                          the public half of the release key, as `go run ./tools/release keygen <file>`
//                          printed it. It is compiled into the app, which then installs the releases
//                          the private half signed, and no others (default: none, and the app only
//                          tells its member that a newer build is on the Portal)
//   DESKTOP_UPDATE_KEY_CREDENTIAL
//                          the id of the Jenkins credential, of the kind "Secret text", that holds the
//                          private half (default: none, and the build is not signed). The key is never
//                          a property or a parameter: whoever reads it can make every installed app
//                          run a program
//   DESKTOP_GITHUB_CREDENTIAL
//                          the id of the Jenkins credential, of the kind "Secret text", that holds a
//                          GitHub token allowed to write this repository's releases (default: none,
//                          and nothing is published). A token is no property or parameter either
//   DESKTOP_RELEASE_BRANCH the branch whose builds are published (default master)
//   DESKTOP_RELEASE_REPOSITORY
//                          the repository the release is made in, as owner/name (default: this one)
//   DESKTOP_GITHUB_API_URL the API of a GitHub other than github.com, such as
//                          https://github.example/api/v3
//
// A release reaches the members through the EFP Portal. The Publish stage
// attaches the two kept files to the GitHub release v<version>, and the
// Portal's administrator pulls the latest release on the Portal's
// /desktop/releases page; the Portal then offers it to every member, who
// need no access to GitHub. Nothing has to be rebuilt or redeployed on the
// Portal's side. An installed app takes a release only when its version
// (internal/version) is greater than its own, and a version that is
// published is never published again: a build that is meant to be an update
// needs the version raised first, and every other build of the release
// branch passes the Publish stage without publishing. The stage reaches
// GitHub through the agent's HTTPS_PROXY when it has one.
//
// Every Go module in the build, the build tool's included, is pinned in
// go.sum, so the public checksum database is not needed.
//
// Not part of this job: the end-to-end check in tools/smoke, which drives the
// real window and needs a signed-in desktop, and a code-signing certificate
// for the executable or an Apple Developer ID for the Mac app (the release
// key above is the app's own and says nothing to Windows or to a Mac).
//
// Not part of this job either: the connectors' tools (jira.exe, aws.zip, ...).
// The app carries none. It downloads each from the EFP Portal when a member
// switches its connector on. The Portal pulls them from the GitHub release of
// the tools' own repository, the way it pulls this app, or its image is
// built with them (the Portal's desktop-tools/README.md), so a new build of
// a tool reaches every PC without a new build of this app.

// The Portal's address and the public half of the release key are compiled
// in. Only a plain web address and a key of the form keygen prints are taken,
// so that nothing else can ride on the command line.
def linkFlags() {
  def flags = []
  def address = (env.DESKTOP_PORTAL_URL ?: '').trim()
  if (address) {
    if (!(address ==~ /https?:\/\/[A-Za-z0-9.-]+(:[0-9]+)?(\/[A-Za-z0-9._~\/-]*)?/)) {
      error "DESKTOP_PORTAL_URL is not a web address: ${address}"
    }
    flags.add("-X main.PortalURL=${address}")
  }
  def key = (env.DESKTOP_UPDATE_PUBLIC_KEY ?: '').trim()
  if (key) {
    if (!(key ==~ /[A-Za-z0-9+\/]{43}=/)) {
      error 'DESKTOP_UPDATE_PUBLIC_KEY is not a public key as tools/release keygen prints it'
    }
    flags.add("-X main.UpdateKey=${key}")
  }
  return flags ? " -ldflags \"${flags.join(' ')}\"" : ''
}

// Whether this build is published: a signed build of the release branch,
// where a token for GitHub is configured. In a multibranch job the branch is
// BRANCH_NAME; in a job that checks one branch out it is GIT_BRANCH, with the
// remote's name in front.
def publishes() {
  if (!(env.DESKTOP_GITHUB_CREDENTIAL ?: '').trim() || !(env.DESKTOP_UPDATE_KEY_CREDENTIAL ?: '').trim()) {
    return false
  }
  def built = (env.BRANCH_NAME ?: env.GIT_BRANCH ?: '').trim()
  def slash = built.indexOf('/')
  if (!env.BRANCH_NAME && slash >= 0) {
    built = built.substring(slash + 1)
  }
  def released = (env.DESKTOP_RELEASE_BRANCH ?: 'master').trim()
  if (built != released) {
    echo "Not published: this is a build of '${built}', and releases are made from '${released}'."
    return false
  }
  return true
}

// The settings above, as environment for the tools. One that is not set is
// left out, so that the agent's own configuration applies. The Windows app
// is pure Go; the Mac app is not, and is built with cgo.
def toolchain(boolean cgo = false) {
  def vars = [cgo ? 'CGO_ENABLED=1' : 'CGO_ENABLED=0']
  if (env.DESKTOP_GO_BIN) { vars.add("PATH+GO=${env.DESKTOP_GO_BIN}") }
  if (env.DESKTOP_NODE_BIN) { vars.add("PATH+NODE=${env.DESKTOP_NODE_BIN}") }
  if (env.DESKTOP_GOPROXY) { vars.add("GOPROXY=${env.DESKTOP_GOPROXY}") }
  if (env.DESKTOP_NPM_REGISTRY) { vars.add("NPM_CONFIG_REGISTRY=${env.DESKTOP_NPM_REGISTRY}") }
  if (env.DESKTOP_GITHUB_API_URL) { vars.add("GITHUB_API_URL=${env.DESKTOP_GITHUB_API_URL}") }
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
    timeout(time: 60, unit: 'MINUTES')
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
                run 'go vet ./internal/... ./tools/...'
                // The app itself is a Windows program, whatever the agent is.
                withEnv(['GOOS=windows', 'GOARCH=amd64']) {
                  run 'go vet -tags desktop,production .'
                }
                // What only a Mac compiles is compiled here too, so that it
                // does not break unseen where there is no Mac agent.
                withEnv(['GOOS=darwin', 'GOARCH=arm64']) {
                  run 'go vet ./internal/... ./tools/...'
                }
                run 'go test ./internal/... ./tools/...'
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
                run 'go tool wails build -clean -s -m -nosyncgomod -skipbindings -trimpath -nocolour -platform windows/amd64' + linkFlags()
              }
            }
            archiveArtifacts artifacts: 'build/bin/efp-desktop.exe', fingerprint: true
          }
        }

        stage('Release') {
          when { expression { (env.DESKTOP_UPDATE_KEY_CREDENTIAL ?: '').trim() } }
          steps {
            script {
              withEnv(toolchain()) {
                // The key is in the tool's environment only, for this one
                // command. The tool also checks that the public half compiled
                // into the app above is this key's other half.
                withCredentials([string(credentialsId: env.DESKTOP_UPDATE_KEY_CREDENTIAL.trim(), variable: 'EFP_DESKTOP_UPDATE_KEY')]) {
                  run 'go run ./tools/release sign build/bin/efp-desktop.exe'
                }
              }
            }
            archiveArtifacts artifacts: 'build/bin/efp-desktop.release.json', fingerprint: true
          }
        }

        stage('Publish') {
          when { expression { publishes() } }
          steps {
            script {
              withEnv(toolchain()) {
                // The token is in the tool's environment only, for this one
                // command. The tool publishes what the stage above signed, as
                // the release of its version, and leaves a version alone that
                // is published already.
                withCredentials([string(credentialsId: env.DESKTOP_GITHUB_CREDENTIAL.trim(), variable: 'GITHUB_TOKEN')]) {
                  run 'go run ./tools/release publish build/bin/efp-desktop.exe'
                }
              }
            }
          }
        }
      }
    }

    // The same steps on a Mac, for a Mac. They come after the Windows build,
    // so that a Mac agent that is away holds nothing back; its two files join
    // the release the stage above made.
    stage('EFP Desktop for a Mac') {
      when {
        beforeAgent true
        expression { (env.DESKTOP_MAC_AGENT_LABEL ?: '').trim() }
      }
      agent { label "${env.DESKTOP_MAC_AGENT_LABEL}" }
      stages {
        stage('Mac toolchain') {
          steps {
            script {
              withEnv(toolchain(true)) {
                sh 'go version'
                sh 'node --version'
                sh 'npm --version'
                sh 'xcode-select -p'
              }
            }
          }
        }

        stage('Mac frontend') {
          steps {
            script {
              withEnv(toolchain(true)) {
                dir('frontend') {
                  sh 'npm ci --no-audit --no-fund'
                  sh 'npm run build'
                }
              }
            }
          }
        }

        stage('Mac checks') {
          steps {
            script {
              withEnv(toolchain(true)) {
                sh 'go vet ./internal/... ./tools/...'
                sh 'go vet -tags desktop,production .'
                // On a Mac these also run what no other system can: lor in a
                // terminal of the app's own, and links inside an archive.
                sh 'go test ./internal/... ./tools/...'
              }
            }
          }
        }

        stage('Mac package') {
          steps {
            script {
              withEnv(toolchain(true)) {
                sh 'go tool wails build -clean -s -m -nosyncgomod -skipbindings -trimpath -nocolour -platform darwin/arm64' + linkFlags()
                // Signed ad hoc, the whole app: a Mac with Apple silicon runs
                // nothing that is not signed at all.
                sh 'codesign --force --deep --sign - "build/bin/EFP Desktop.app"'
                sh 'codesign --verify --deep --strict "build/bin/EFP Desktop.app"'
                // The app is a folder; what is kept, signed and downloaded is a zip of it.
                sh 'go run ./tools/release pack "build/bin/EFP Desktop.app"'
              }
            }
            archiveArtifacts artifacts: 'build/bin/efp-desktop-darwin-arm64.zip', fingerprint: true
          }
        }

        stage('Mac release') {
          when { expression { (env.DESKTOP_UPDATE_KEY_CREDENTIAL ?: '').trim() } }
          steps {
            script {
              withEnv(toolchain(true)) {
                withCredentials([string(credentialsId: env.DESKTOP_UPDATE_KEY_CREDENTIAL.trim(), variable: 'EFP_DESKTOP_UPDATE_KEY')]) {
                  sh 'go run ./tools/release sign build/bin/efp-desktop-darwin-arm64.zip'
                }
              }
            }
            archiveArtifacts artifacts: 'build/bin/efp-desktop-darwin-arm64.release.json', fingerprint: true
          }
        }

        stage('Mac publish') {
          when { expression { publishes() } }
          steps {
            script {
              withEnv(toolchain(true)) {
                withCredentials([string(credentialsId: env.DESKTOP_GITHUB_CREDENTIAL.trim(), variable: 'GITHUB_TOKEN')]) {
                  sh 'go run ./tools/release publish build/bin/efp-desktop-darwin-arm64.zip'
                }
              }
            }
          }
        }
      }
    }
  }
}
