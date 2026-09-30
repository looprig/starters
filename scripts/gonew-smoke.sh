#!/usr/bin/env bash
# gonew-smoke.sh MODULE...
#
# Templates each starter from THIS git checkout with gonew, the way a user
# does from the module proxy:
#
#   go run golang.org/x/tools/cmd/gonew@latest github.com/looprig/starters/<module> example.com/myapp
#
# then vets, builds and tests the copy standalone (GOWORK=off). It proves
# that the committed tree -- not the working tree -- is a complete template.
#
# How it reaches a checkout instead of GitHub: GOPRIVATE sends only
# github.com/looprig/starters to version control (every other module still
# comes from the proxy), and a throwaway git config rewrites that URL to this
# repository's path. It templates HEAD, so commit first; uncommitted changes
# are not tested (the script says so).
set -euo pipefail

if [[ $# -eq 0 ]]; then
	echo "usage: $0 MODULE..." >&2
	exit 2
fi

repo="$(git rev-parse --show-toplevel)"
rev="$(git -C "$repo" rev-parse HEAD)"
if [[ -n "$(git -C "$repo" status --porcelain -- ':!*/web/dist/*')" ]]; then
	echo "gonew-smoke: WARNING: the working tree has uncommitted changes; templating HEAD ($rev) only" >&2
fi

work="$(mktemp -d)"
trap 'chmod -R u+w "$work" 2>/dev/null || true; rm -rf "$work"' EXIT

gitconfig="$work/gitconfig"
git config --file "$gitconfig" url."file://$repo".insteadOf "https://github.com/looprig/starters"

export GIT_CONFIG_GLOBAL="$gitconfig"
export GIT_ALLOW_PROTOCOL="file:https:ssh"
export GOPRIVATE="github.com/looprig/starters"
export GOFLAGS="-modcacherw"
export GOWORK=off

gonew="$work/bin/gonew"
GOBIN="$work/bin" go install golang.org/x/tools/cmd/gonew@latest

for module in "$@"; do
	echo "== gonew github.com/looprig/starters/$module@$rev"
	dest="$work/$module"
	"$gonew" "github.com/looprig/starters/$module@$rev" "example.com/$module-smoke" "$dest"
	grep -q "^module example.com/$module-smoke$" "$dest/go.mod"
	if [[ -d "$dest/web" ]]; then
		(cd "$dest/web" && npm ci --no-audit --no-fund && npm run build)
	fi
	(cd "$dest" && go vet ./... && go build ./... && go test ./...)
done
echo "gonew-smoke: ok ($*)"
