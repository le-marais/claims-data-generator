#!/usr/bin/env bash
# Builds every download of a release into a folder, from any platform:
#   tools/release/build.sh v0.1.0 dist
# File names carry no version, so the "latest release" links never change.
# Windows gets the bare program, to double-click; Mac and Linux get an archive,
# which keeps the file executable.
set -euo pipefail

version=${1:?usage: build.sh VERSION FOLDER}
mkdir -p "${2:?usage: build.sh VERSION FOLDER}"
out=$(cd "$2" && pwd)
cd "$(dirname "$0")/../.."
if [ -n "$(ls -A "$out")" ]; then
    echo "build.sh: $out is not empty" >&2
    exit 1
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# The licences of everything compiled in, which each asks to travel with it.
licences() {
    echo "claimsgen $version"
    echo
    cat LICENSE
    go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/claimsgen | sort -u |
        while read -r path number dir; do
            found=
            for file in "$dir"/LICENSE* "$dir"/NOTICE* "$dir"/THIRD_PARTY_LICENSES/*; do
                [ -f "$file" ] || continue
                found=1
                printf '\n%s\n%s %s - %s\n\n' "----------------------------------------" "$path" "$number" "${file#"$dir"/}"
                cat "$file"
            done
            if [ -z "$found" ]; then
                echo "build.sh: no licence found for $path" >&2
                exit 1
            fi
        done
    printf '\n%s\nThe Go standard library and runtime\n\n' "----------------------------------------"
    cat "$(go env GOROOT)/LICENSE"
}
licences > "$work/LICENSES.txt"
cp "$work/LICENSES.txt" "$out/"

build() { # os arch file
    CGO_ENABLED=0 GOOS=$1 GOARCH=$2 go build -trimpath \
        -ldflags "-s -w -X main.version=$version" -o "$3" ./cmd/claimsgen
}
build windows amd64 "$out/claimsgen.exe"
build windows arm64 "$out/claimsgen-windows-arm64.exe"
for target in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64; do
    os=${target%/*} arch=${target#*/}
    build "$os" "$arch" "$work/claimsgen"
    tar -czf "$out/claimsgen-$os-$arch.tar.gz" -C "$work" claimsgen LICENSES.txt
done

cd "$out"
if command -v sha256sum > /dev/null; then sha256sum -- *; else shasum -a 256 -- *; fi > "$work/SHA256SUMS"
mv "$work/SHA256SUMS" .
