#!/usr/bin/env bash
# Builds Spark for a Mac with Apple silicon and publishes it into the
# GitHub release of its version: the Jenkins job's Mac stages, for when
# Jenkins has no Mac agent. Run it on a Mac, in a checkout of origin/master
# at the version to release (the Windows release's, when that came first):
#
#   tools/mac/release.sh                 check, build, sign, describe and publish
#   tools/mac/release.sh --no-publish    the same, without publishing
#   tools/mac/release.sh --no-tests      without go vet and go test
#
# The Mac needs what the Jenkinsfile says a Mac agent needs: Go, Node.js with
# npm, and Xcode's command line tools (xcode-select --install) for the
# compiler and codesign.
#
# It reads the settings the Jenkins job reads, from the environment:
#   DESKTOP_PORTAL_URL          the EFP Portal built into the app; the same as
#                               the Windows build's (default: none, and the
#                               member types it)
#   DESKTOP_MAIN_MODEL          the model a main assistant works with until the
#                               member picks another: provider/model, or the
#                               model alone, or several with commas between
#                               them, or none; the same as the Windows build's
#                               (default: gpt-6.1-sol, which the app names
#                               itself when this is not set)
#   DESKTOP_GOPROXY             a Go module proxy
#   DESKTOP_NPM_REGISTRY        an npm registry
#   DESKTOP_GITHUB_API_URL      the API of a GitHub other than github.com
#   DESKTOP_RELEASE_REPOSITORY  owner/name of the repository published to
#                               (default: the app's own)
#   DESKTOP_RELEASE_BRANCH      releases are made from this branch's commits
#                               (default master)
#
# To publish it asks for a GitHub token that may write the repository's
# releases, before the build starts and without showing it, unless
# GITHUB_TOKEN is set. A token is never an argument.
#
# What it makes is in build/bin: Spark.app, Spark-darwin-arm64.zip and
# Spark-darwin-arm64.release.json. Publishing adds the last two to the release
# v<version>, beside the Windows files, or makes the release when the Mac
# comes first. An administrator then pulls the release again on the EFP
# Portal (/desktop/releases), which takes every platform it holds.
set -euo pipefail

say() { printf '\n== %s\n' "$*" >&2; }
note() { printf '%s\n' "$*" >&2; }
die() { printf 'release.sh: %s\n' "$*" >&2; exit 1; }

publish=1
tests=1
for arg in "$@"; do
  case "$arg" in
    --no-publish) publish=0 ;;
    --no-tests) tests=0 ;;
    -h | --help)
      sed -n '2,/^set -euo pipefail$/p' "$0" | sed -e '$d' -e 's/^# \{0,1\}//'
      exit 0
      ;;
    *) die "$arg is not an option: --no-publish, --no-tests or --help" ;;
  esac
done

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

APP="build/bin/Spark.app"
PLATFORM="darwin-arm64"
ZIP="build/bin/Spark-$PLATFORM.zip"
STATEMENT="build/bin/Spark-$PLATFORM.release.json"

say "What is built"
[[ "$(uname -s)" == "Darwin" ]] || die "this builds the Mac app, and only a Mac can: its window is the system's WebKit, reached through cgo"
for tool in git go node npm codesign xcode-select; do
  command -v "$tool" >/dev/null 2>&1 || die "$tool is not on the PATH"
done
xcode-select -p >/dev/null 2>&1 || die "Xcode's command line tools are missing: run xcode-select --install"

version="$(sed -n 's/^const Number = "\([^"]*\)".*/\1/p' internal/version/version.go)"
[[ -n "$version" ]] || die "internal/version/version.go names no version"
commit="$(git rev-parse HEAD)"
note "Spark $version for $PLATFORM, from $commit"

portal="${DESKTOP_PORTAL_URL:-}"
portal="${portal#"${portal%%[![:space:]]*}"}"
portal="${portal%"${portal##*[![:space:]]}"}"
if [[ -n "$portal" ]]; then
  address='^https?://[A-Za-z0-9.-]+(:[0-9]+)?(/[A-Za-z0-9._~/-]*)?$'
  [[ "$portal" =~ $address ]] || die "DESKTOP_PORTAL_URL is not a web address: $portal"
  note "The EFP Portal built in: $portal"
else
  note "No EFP Portal is built in (DESKTOP_PORTAL_URL): a member types it. The Windows build must have none either."
fi

model="$(printf '%s' "${DESKTOP_MAIN_MODEL:-}" | tr -d '[:space:]')"
if [[ -n "$model" ]]; then
  one='[A-Za-z0-9._@:-]+(/[A-Za-z0-9._@:/-]+)?'
  [[ "$model" =~ ^$one(,$one)*$ ]] || die "DESKTOP_MAIN_MODEL is not a list of models, each provider/model or a model alone: $model"
  note "The main assistant's model built in: $model"
else
  note "DESKTOP_MAIN_MODEL is not set: the app names its own model for the main assistant, GPT-6.1 Sol. The Windows build must leave it unset too: none is another value, the platform's default."
fi

if [[ -n "$(git status --porcelain --untracked-files=no)" ]]; then
  if [[ $publish -eq 1 ]]; then
    die "the checkout has changes that are not committed: a published build is made from a commit"
  fi
  note "The checkout has changes that are not committed; this build is not published."
fi

token=""
if [[ $publish -eq 1 ]]; then
  branch="${DESKTOP_RELEASE_BRANCH:-master}"
  git rev-parse --verify --quiet "origin/$branch" >/dev/null || die "there is no origin/$branch here: git fetch origin first"
  git merge-base --is-ancestor HEAD "origin/$branch" ||
    die "$commit is not on origin/$branch, and releases are made from there: git fetch origin, then check out origin/$branch"
  token="${GITHUB_TOKEN:-}"
  if [[ -z "$token" ]]; then
    [[ -t 0 ]] || die "GITHUB_TOKEN is not set, and there is no terminal to ask for it"
    read -r -s -p "GitHub token that may write the releases (not shown): " token
    printf '\n' >&2
  fi
  [[ -n "$token" ]] || die "no token was given"
  note "Publishing to the release v$version once the build is made."
fi

export CGO_ENABLED=1
if [[ -n "${DESKTOP_GOPROXY:-}" ]]; then export GOPROXY="$DESKTOP_GOPROXY"; fi
if [[ -n "${DESKTOP_NPM_REGISTRY:-}" ]]; then export NPM_CONFIG_REGISTRY="$DESKTOP_NPM_REGISTRY"; fi
if [[ -n "${DESKTOP_GITHUB_API_URL:-}" ]]; then export GITHUB_API_URL="$DESKTOP_GITHUB_API_URL"; fi

say "Toolchain"
go version
node --version
npm --version
xcode-select -p

say "Frontend"
(cd frontend && npm ci --no-audit --no-fund && npm run build)

if [[ $tests -eq 1 ]]; then
  say "Checks"
  go vet ./internal/... ./tools/...
  go vet -tags desktop,production . ./internal/desktop
  go test ./internal/... ./tools/...
else
  note "Checks skipped (--no-tests)."
fi

say "Package"
link=()
[[ -n "$portal" ]] && link+=("-X main.PortalURL=$portal")
[[ -n "$model" ]] && link+=("-X main.MainModel=$model")
if [[ ${#link[@]} -gt 0 ]]; then
  go tool wails build -clean -s -m -nosyncgomod -skipbindings -trimpath -nocolour -platform "darwin/arm64" -ldflags "${link[*]}"
else
  go tool wails build -clean -s -m -nosyncgomod -skipbindings -trimpath -nocolour -platform "darwin/arm64"
fi
[[ -d "$APP" ]] || die "the build made no $APP"
# The brand package's own Mac icon, in place of the one Wails makes from
# build/appicon.png.
cp build/darwin/Spark.icns "$APP/Contents/Resources/iconfile.icns"
# Signed ad hoc, the whole app: a Mac with Apple silicon runs nothing that is
# not signed at all.
codesign --force --deep --sign - "$APP"
codesign --verify --deep --strict "$APP"

say "Describe"
go run ./tools/release describe "$APP"
[[ -f "$ZIP" && -f "$STATEMENT" ]] || die "describe made no $ZIP and $STATEMENT"

if [[ $publish -eq 1 ]]; then
  say "Publish"
  GITHUB_TOKEN="$token" GIT_COMMIT="$commit" go run ./tools/release publish "$ZIP"
  token=""
  note ""
  note "Published. On the EFP Portal, an administrator pulls the release v$version again on /desktop/releases."
else
  note ""
  note "Built and described, not published: $ZIP and $STATEMENT."
fi
