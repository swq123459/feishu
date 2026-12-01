#!/usr/bin/env bash
# Cross-compile static feishu binaries and pack them into per-platform release
# archives: dist/feishu.<goos>-<goarch>.tar.gz (.zip on Windows), plus a
# checksum manifest for the GitHub release page.
#
# Usage:
#   ./build-release.sh                        # all default platforms
#   PLATFORMS="linux/amd64" ./build-release.sh
#   VERSION=v0.1.0 ./build-release.sh         # default: git describe --tags
set -euo pipefail

cd "$(dirname "$0")"

BINARY="feishu"
DIST_DIR="dist"
PLATFORMS="${PLATFORMS:-linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64}"
VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"

if ! command -v go >/dev/null 2>&1; then
	echo "error: go toolchain not found in PATH" >&2
	exit 1
fi

TAR_OWNER=()
if tar --version 2>/dev/null | grep -q "GNU tar"; then
	TAR_OWNER=(--owner=0 --group=0 --numeric-owner)
fi

# Large binary per target: 10MB+ compressed x 6 platforms adds up fast in a
# tmpfs, so stage inside the repo and clean up per iteration instead.
STAGE_DIR="$DIST_DIR/.stage"

rm -rf "$DIST_DIR"
mkdir -p "$STAGE_DIR"

archives=()

for platform in $PLATFORMS; do
	os="${platform%/*}"
	arch="${platform#*/}"

	bin="$BINARY"
	if [ "$os" = "windows" ]; then
		bin="$BINARY.exe"
	fi

	echo "==> building $os/$arch (version $VERSION)"

	rm -rf "${STAGE_DIR:?}/"*
	CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build \
		-tags netgo \
		-trimpath \
		-ldflags "-s -w -X main.version=$VERSION" \
		-o "$STAGE_DIR/$bin" \
		.

	cp README.md "$STAGE_DIR/"
	if [ -f LICENSE ]; then
		cp LICENSE "$STAGE_DIR/"
	fi

	name="$BINARY.$os-$arch"
	if [ "$os" = "windows" ]; then
		if ! command -v zip >/dev/null 2>&1; then
			echo "error: zip not found, needed for the windows archive" >&2
			exit 1
		fi
		(cd "$STAGE_DIR" && zip -q -r "$OLDPWD/$DIST_DIR/$name.zip" .)
		archives+=("$DIST_DIR/$name.zip")
	else
		tar "${TAR_OWNER[@]}" -czf "$DIST_DIR/$name.tar.gz" -C "$STAGE_DIR" .
		archives+=("$DIST_DIR/$name.tar.gz")
	fi
done

rm -rf "$STAGE_DIR"

cd "$DIST_DIR"
if command -v sha256sum >/dev/null 2>&1; then
	sha256sum ./* >checksums.txt
else
	shasum -a 256 ./* >checksums.txt
fi
cd ..

echo
echo "==> artifacts in $DIST_DIR/"
for archive in "${archives[@]}"; do
	printf '    %-40s %s\n' "$(basename "$archive")" "$(du -h "$archive" | cut -f1)"
done
printf '    %-40s\n' "checksums.txt"
