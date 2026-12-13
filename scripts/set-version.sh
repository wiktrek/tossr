#!/bin/sh
# Sets the app version in internal/version/version.go.
#   scripts/set-version.sh 0.0.2          update the file
#   scripts/set-version.sh 0.0.2 --tag    also commit it and tag v0.0.2
set -eu
cd "$(dirname "$0")/.."
v=${1:-}; v=${v#v}
if ! printf '%s' "$v" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
	echo "usage: $0 X.Y.Z [--tag]" >&2
	exit 1
fi
file=internal/version/version.go
sed -i.bak "s/^const Version = \".*\"/const Version = \"$v\"/" "$file" && rm -f "$file.bak"
echo "version set to $v in $file"
if [ "${2:-}" = "--tag" ]; then
	git add "$file"
	git commit -m "chore: version $v" -- "$file"
	git tag "v$v"
	echo "tagged v$v (push with: git push && git push origin v$v)"
fi
