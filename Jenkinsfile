// Builds Spark from a clean checkout: the Windows executable,
// build/bin/Spark.exe, kept with the build, and next to it the
// statement that describes it (build/bin/Spark.release.json): its
// version, size and SHA-256, which installed apps check an update against. A
// build of the release branch whose version is new is published as a GitHub
// release, which is where the EFP Portal gets it from.
//
// Where a Mac agent is named (DESKTOP_MAC_AGENT_LABEL), the same checkout is
// then built there for a Mac with Apple silicon: the app, packed as
// build/bin/Spark-darwin-arm64.zip, and its statement,
// build/bin/Spark-darwin-arm64.release.json, published into the same
// GitHub release. Without that label the job
// builds for Windows alone, as it always did, and tools/mac/release.sh makes
// the Mac's part of the release by hand, on a Mac.
//
// The steps are the ones in docs/BUILDING.md and run the same on a laptop:
//   frontend   npm ci, npm run build      the type check and the bundle (frontend/dist)
//   checks     go vet, go test            the Go tests run a whole conversation against stand-ins
//   package    go tool wails build        embeds the bundle, the icon and the version information
//   describe   go run ./tools/release     states which version the executable is, its size and SHA-256
//   publish    go run ./tools/release     attaches the two files to the GitHub release v<version>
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
// allows it once in System Settings > Privacy & Security (docs/BUILDING.md,
// "On a Mac").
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
//   DESKTOP_PORTAL_URL     the EFP Portal the app talks to, and updates itself from, until a member
//                          names another in Settings, such as https://portal.example (default: none,
//                          and the member types it)
//   DESKTOP_MAIN_MODEL     the model a main assistant works with until the member picks another for
//                          it: as the model menu names it, such as google-vertex/gemini-3.7-pro, or
//                          the model alone, such as gpt-6.1-sol, which is that model from whichever
//                          provider a sandbox has it; several with commas between them, and the
//                          first one a sandbox offers is taken; none for the platform's default
//                          (default: gpt-6.1-sol, which the app itself names when this is not set)
//   DESKTOP_GITHUB_CREDENTIAL
//                          the id of the Jenkins credential, of the kind "Secret text", that holds a
//                          GitHub token allowed to write this repository's releases (default: none,
//                          and nothing is published). A token is never a property or a parameter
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
// for the executable or an Apple Developer ID for the Mac app.
//
// Not part of this job either: the connectors' tools (jira.exe, aws.zip, ...).
// The app carries none. It downloads each from the EFP Portal when a member
// switches its connector on. The Portal pulls them from the GitHub release of
// the tools' own repository, the way it pulls this app, or its image is
// built with them (the Portal's desktop-tools/README.md), so a new build of
// a tool reaches every PC without a new build of this app.

// The Portal's address and the main assistant's model are compiled in. Only
// a plain web address and plain model ids are taken, so that nothing else can
// ride on the command line. With no model set nothing is passed, and the app
// names its own (desktop.DefaultMainModel).
def linkFlags() {
  def flags = []
  def address = (env.DESKTOP_PORTAL_URL ?: '').trim()
  if (address) {
    if (!(address ==~ /https?:\/\/[A-Za-z0-9.-]+(:[0-9]+)?(\/[A-Za-z0-9._~\/-]*)?/)) {
      error "DESKTOP_PORTAL_URL is not a web address: ${address}"
    }
    flags << "-X main.PortalURL=${address}"
  }
  def model = (env.DESKTOP_MAIN_MODEL ?: '').replaceAll(/\s/, '')
  if (model) {
    if (!(model ==~ /[A-Za-z0-9._@:-]+(\/[A-Za-z0-9._@:\/-]+)?(,[A-Za-z0-9._@:-]+(\/[A-Za-z0-9._@:\/-]+)?)*/)) {
      error "DESKTOP_MAIN_MODEL is not a list of models, each provider/model or a model alone: ${model}"
    }
    flags << "-X main.MainModel=${model}"
  }
  return flags ? " -ldflags \"${flags.join(' ')}\"" : ''
}

// Whether this build is published: a build of the release branch, where a
// token for GitHub is configured. In a multibranch job the branch is
// BRANCH_NAME; in a job that checks one branch out it is GIT_BRANCH, with the
// remote's name in front.
def publishes() {
  if (!(env.DESKTOP_GITHUB_CREDENTIAL ?: '').trim()) {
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
    stage('Spark') {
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
                  run 'go vet -tags desktop,production . ./internal/desktop'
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
            archiveArtifacts artifacts: 'build/bin/Spark.exe', fingerprint: true
          }
        }

        stage('Describe') {
          steps {
            script {
              withEnv(toolchain()) {
                run 'go run ./tools/release describe build/bin/Spark.exe'
              }
            }
            archiveArtifacts artifacts: 'build/bin/Spark.release.json', fingerprint: true
          }
        }

        stage('Publish') {
          when { expression { publishes() } }
          steps {
            script {
              withEnv(toolchain()) {
                // The token is in the tool's environment only, for this one
                // command. The tool publishes what the stage above described,
                // as the release of its version, and leaves a version alone
                // that is published already.
                withCredentials([string(credentialsId: env.DESKTOP_GITHUB_CREDENTIAL.trim(), variable: 'GITHUB_TOKEN')]) {
                  run 'go run ./tools/release publish build/bin/Spark.exe'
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
    stage('Spark for a Mac') {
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
                sh 'go vet -tags desktop,production . ./internal/desktop'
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
                // The brand package's own Mac icon, in place of the one Wails
                // makes from build/appicon.png.
                sh 'cp build/darwin/Spark.icns build/bin/Spark.app/Contents/Resources/iconfile.icns'
                // Signed ad hoc, the whole app: a Mac with Apple silicon runs
                // nothing that is not signed at all.
                sh 'codesign --force --deep --sign - "build/bin/Spark.app"'
                sh 'codesign --verify --deep --strict "build/bin/Spark.app"'
                // The app is a folder; what is kept, described and downloaded is a zip of it.
                sh 'go run ./tools/release pack "build/bin/Spark.app"'
              }
            }
            archiveArtifacts artifacts: 'build/bin/Spark-darwin-arm64.zip', fingerprint: true
          }
        }

        stage('Mac describe') {
          steps {
            script {
              withEnv(toolchain(true)) {
                sh 'go run ./tools/release describe build/bin/Spark-darwin-arm64.zip'
              }
            }
            archiveArtifacts artifacts: 'build/bin/Spark-darwin-arm64.release.json', fingerprint: true
          }
        }

        stage('Mac publish') {
          when { expression { publishes() } }
          steps {
            script {
              withEnv(toolchain(true)) {
                withCredentials([string(credentialsId: env.DESKTOP_GITHUB_CREDENTIAL.trim(), variable: 'GITHUB_TOKEN')]) {
                  sh 'go run ./tools/release publish build/bin/Spark-darwin-arm64.zip'
                }
              }
            }
          }
        }
      }
    }
  }
}
