#!/bin/sh
# Build the topictree binaries for every supported platform from the source in
# this folder. Needs Go 1.26 or later, or run it in the official Go image with
# the source mounted read-only (see the repository's README, "Building").
#
#   build.sh <folder>   write topictree-<os>-<arch>[.exe] into <folder>
#   build.sh --tar      write them to stdout as a tar stream
#   build.sh --sum      print the source checksum only
#
# The binaries carry the SHA-256 of their source (`topictree version --source`),
# so the tests can tell when a committed binary is older than its source.
set -eu
case $0 in */*) here=${0%/*} ;; *) here=. ;; esac
here=$(cd "$here" && pwd)
targets="linux/amd64 linux/arm64 darwin/arm64 darwin/amd64 windows/amd64"

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum | cut -d' ' -f1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 | cut -d' ' -f1
	else
		echo "build.sh: neither sha256sum nor shasum is installed" >&2
		exit 1
	fi
}

# The source the checksum covers: the module files, the patterns, the
# assistant's texts built in (assistant/), every Go file that is not a test
# (the internal/ packages' too), and the vendored modules as they are checked in.
srcsum() {
	(
		cd "$here"
		{
			LC_ALL=C ls go.mod go.sum patterns.txt ./*.go | sed 's|^\./||' | grep -v '_test\.go$'
			find assistant vendor -type f
			find internal -type f -name '*.go' ! -name '*_test.go'
		} | LC_ALL=C sort | while IFS= read -r f; do
			printf '%s\n' "$f"
			cat "$f"
		done
	) | sha256
}

mode=${1:?usage: build.sh <folder> | --tar | --sum}
[ -f "$here/go.sum" ] && [ -f "$here/vendor/modules.txt" ] || {
	echo "build.sh: go.sum or the vendor folder is missing; the vendored modules are part of the source" >&2
	exit 1
}
# The compiler follows a symbolic link, and the checksum reads plain files: a
# link among the sources would be built without being counted, so none may be
# there.
odd=$(cd "$here" && {
	find vendor ! -type d ! -type f
	find . -maxdepth 1 \( -name '*.go' -o -name go.mod -o -name go.sum -o -name patterns.txt \) ! -type f
	find assistant ! -type d ! -type f
	find internal ! -type d ! -type f
} | head -n 1)
[ -z "$odd" ] || {
	echo "build.sh: $odd is not a plain file; the source holds plain files only" >&2
	exit 1
}
sum=$(srcsum)
[ ${#sum} = 64 ] || {
	echo "build.sh: could not compute the source checksum" >&2
	exit 1
}
if [ "$mode" = --sum ]; then
	echo "$sum"
	exit 0
fi
if [ "$mode" = --tar ]; then
	out=$(mktemp -d)
else
	mkdir -p "$mode"
	out=$(cd "$mode" && pwd)
fi
for t in $targets; do
	os=${t%/*}
	arch=${t#*/}
	ext=
	[ "$os" = windows ] && ext=.exe
	(cd "$here" && CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -mod=vendor -buildvcs=false -trimpath \
		-ldflags "-s -w -X main.srcsum=$sum" -o "$out/topictree-$os-$arch$ext" .) >&2
done
if [ "$mode" = --tar ]; then
	tar -C "$out" -cf - .
fi
echo "built $(echo "$targets" | wc -w | tr -d ' ') binaries, source $sum" >&2
