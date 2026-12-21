#!/usr/bin/env bash
# The checks of the CI (.github/workflows/ci.yml) on this computer, in the working tree: gofmt, go vet and the linters
# of the CI in both modules (on another system than Linux for Linux too, where the CI runs), the tests of the
# repository (tools/repotest) that check the rules of CONTRIBUTING.md (the width of documents and comments, the dark
# colors of the styles, the handbook site, the catalog) and the workflows, Prettier, ESLint and helm lint; then, unless
# --quick, the tests of Go with the race detector and the UI tests, which take minutes. It stops at the first check
# that fails.
# The pre-push hook (tools/githooks/pre-push) runs it with --quick.
#
#   tools/check.sh [--quick]
set -euo pipefail
cd "$(dirname "$0")/.."

quick=false
case "${1:-}" in
  --quick) quick=true ;;
  '') ;;
  *)
    echo "usage: tools/check.sh [--quick]" >&2
    exit 2
    ;;
esac

step() { printf '\n== %s\n' "$*"; }

need() {
  if ! command -v "$1" >/dev/null; then
    echo "tools/check.sh: $1 is missing ($2)" >&2
    exit 1
  fi
}
need go "https://go.dev/dl/"
need golangci-lint "go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0"
need node "Node.js 20 or newer"
need npm "it comes with Node.js"
need helm "https://helm.sh/docs/intro/install/"

# the linters that fail the CI, as its workflow names them
linters=$(sed -n 's/^ *linters=//p' .github/workflows/ci.yml)
if [ -z "$linters" ]; then
  echo "tools/check.sh: no linters=… in .github/workflows/ci.yml" >&2
  exit 1
fi

step gofmt
unformatted=$(gofmt -l cmd internal plugin tools ./*.go)
if [ -n "$unformatted" ]; then
  echo "not formatted with gofmt (golangci-lint fmt formats them):" >&2
  echo "$unformatted" >&2
  exit 1
fi

for module in . plugin; do
  step "go vet and golangci-lint ($module)"
  (cd "$module" && go vet ./... && golangci-lint run --enable-only "$linters" ./...)
  # The CI runs on Linux, and some files are built only there (internal/sandbox/sandbox_linux.go): elsewhere they are
  # checked for Linux as well, or the CI is the first to read them.
  if [ "$(uname -s)" != Linux ]; then
    step "go vet and golangci-lint ($module, for Linux)"
    (cd "$module" && GOOS=linux go vet ./... && GOOS=linux golangci-lint run --enable-only "$linters" ./...)
  fi
done

step "the rules of CONTRIBUTING.md and the workflows of GitHub (go test ./tools/repotest)"
go test -count=1 -run '^TestThe(Documents|Comments|Styles|HandbookSite|Catalog|Workflows)' ./tools/repotest

step "Prettier and ESLint"
if [ ! -d node_modules ]; then npm ci --no-audit --no-fund; fi
npm run -s format:check
npm run -s lint

step "helm lint"
# without the notes on the files of the chart that are links to deploy/monitoring
{ helm lint --quiet deploy/helm/camus 2>&1; } | { grep -v 'found symbolic link in path' || true; }

if $quick; then
  printf '\nThe quick checks pass. The tests of Go and the UI are left out: tools/check.sh runs them too.\n'
  exit 0
fi

step "go test -race (Camus)"
go test -race -timeout 30m ./...
step "go test -race (plugin)"
(cd plugin && go test -race ./...)

step "UI tests"
if ! git diff --quiet -- content themes extensions; then
  echo "note: the UI tests take content/, themes/ and extensions/ from the Git index; changes not staged there are" \
    "not tested"
fi
go build -o camus ./cmd/camus
(cd internal/ui/test && { [ -d node_modules ] || npm ci --no-audit --no-fund; } && npm test)

printf '\nAll checks of the CI pass.\n'
