#!/bin/sh
# Installs the topictree command from a GitHub Release of KitSprout/topictree:
# the file for this system and the Release's SHA256SUMS are downloaded or
# read from a local folder. The verified binary is put in place before it
# updates Claude Code's personal skills. The installer never asks for root.
#
#   curl -fsSL https://kitsprout.github.io/topictree/install.sh | sh
#   curl -fsSL …/install.sh | sh -s -- --version v<version> --dir /usr/local/bin
#
# Options: --version <tag> (default: the latest Release), --dir <folder> (default:
# $TOPICTREE_INSTALL_DIR, else ~/.local/bin), --from <folder> (local Release
# files). Needs sha256sum or shasum, and curl, or a wget that can be limited to
# HTTPS, for downloads. On Windows it runs in Git Bash and writes topictree.exe.
set -eu

# Everything runs from main, called on the last line: a download cut short
# runs nothing.
main() {
	repo=KitSprout/topictree
	version=latest
	from=
	dir=${TOPICTREE_INSTALL_DIR:-${HOME:-}/.local/bin}

	say() { printf '%s\n' "$*"; }
	die() {
		printf 'topictree install: %s\n' "$*" >&2
		exit 1
	}

	while [ $# -gt 0 ]; do
		case $1 in
		--version)
			[ $# -ge 2 ] || die "--version needs a Release's tag: v followed by its version"
			version=$2
			shift 2
			;;
		--dir)
			[ $# -ge 2 ] || die "--dir needs a folder"
			dir=$2
			shift 2
			;;
		--from)
			[ $# -ge 2 ] && [ -n "$2" ] || die "--from needs a folder"
			from=$2
			case $from in
			-*) from=./$from ;;
			esac
			shift 2
			;;
		-h | --help)
			say "Installs the topictree command from a GitHub Release of $repo."
			say "Options: --version <tag> (default: the latest Release), --dir <folder> (default: \$TOPICTREE_INSTALL_DIR, else ~/.local/bin), --from <folder> (local Release files)."
			exit 0
			;;
		*) die "unknown option '$1' (the options are --version <tag>, --dir <folder> and --from <folder>)" ;;
		esac
	done
	case $version in
	latest | v*) ;;
	*) version=v$version ;;
	esac
	[ -n "$dir" ] || die "no folder to install into: give --dir <folder>"

	case $(uname -s 2>/dev/null) in
	Linux) os=linux ;;
	Darwin) os=darwin ;;
	MINGW* | MSYS* | CYGWIN* | Windows_NT) os=windows ;;
	*) die "no build of topictree for $(uname -s 2>/dev/null): Linux, macOS and Windows only" ;;
	esac
	case $(uname -m 2>/dev/null) in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) die "no build of topictree for $(uname -m 2>/dev/null): amd64 and arm64 only" ;;
	esac
	asset=topictree-$os-$arch
	name=topictree
	if [ "$os" = windows ]; then
		[ "$arch" = amd64 ] || die "no build of topictree for Windows on arm64"
		asset=$asset.exe
		name=topictree.exe
	fi

	if [ -z "$from" ]; then
		if [ "$version" = latest ]; then
			base=https://github.com/$repo/releases/latest/download
		else
			base=https://github.com/$repo/releases/download/$version
		fi
		# The test suite reads the files from a folder of its own.
		base=${TT_DOWNLOAD_BASE:-$base}

		# Only HTTPS, TLS 1.2 or later, with curl and with wget (as rustup asks of
		# curl); the suite's folder is a file: URL, which only curl reads.
		if command -v curl >/dev/null 2>&1; then
			if [ -n "${TT_DOWNLOAD_BASE:-}" ]; then
				fetch() { curl --proto '=https,file' --tlsv1.2 -fsSL -o "$2" "$1"; }
			else
				fetch() { curl --proto '=https' --tlsv1.2 -fsSL -o "$2" "$1"; }
			fi
		elif command -v wget >/dev/null 2>&1; then
			if wget --help 2>&1 | grep -q -- --https-only && wget --help 2>&1 | grep -q -- --secure-protocol; then
				# --https-only limits only the links wget follows, not the address it is given.
				case $base in
				https://*) ;;
				*) die "wget downloads only from an https:// address; install curl, or give an https:// address" ;;
				esac
				# GNU wget 1.x follows a redirect to http:// despite --https-only, so it is
				# stopped at every redirect and each address is checked here. wget2 refuses
				# such a redirect by itself, but may end with 0 and no file.
				case $(wget --version 2>&1 | head -n 1) in
				"GNU Wget2"*)
					fetch() { wget --https-only --secure-protocol=TLSv1_2 -q -O "$2" "$1" && [ -s "$2" ]; }
					;;
				*)
					fetch() {
						url=$1 hop=0
						while [ $hop -le 10 ]; do
							if head=$(wget --https-only --secure-protocol=TLSv1_2 --max-redirect=0 -q -S -O "$2" "$url" 2>&1); then
								return 0
							fi
							url=$(printf '%s\n' "$head" | tr -d '\r' | sed -n 's/^ *[Ll]ocation: *//p' | tail -n 1)
							case $url in
							https://*) hop=$((hop + 1)) ;;
							'')
								[ -z "$head" ] || printf '%s\n' "$head" >&2
								return 1
								;;
							*) die "the download was sent on to $url, which is not an https:// address; nothing installed" ;;
							esac
						done
						return 1
					}
					;;
				esac
			else
				die "this wget cannot be limited to HTTPS with TLS 1.2 or later; install curl and run the installer again"
			fi
		else
			die "neither curl nor wget is installed"
		fi
	fi
	if command -v sha256sum >/dev/null 2>&1; then
		sum() { sha256sum "$1" | cut -d' ' -f1; }
	elif command -v shasum >/dev/null 2>&1; then
		sum() { shasum -a 256 "$1" | cut -d' ' -f1; }
	else
		die "neither sha256sum nor shasum is installed, so the download cannot be checked"
	fi

	tmp=$(mktemp -d "${TMPDIR:-/tmp}/topictree.XXXXXX" 2>/dev/null || mktemp -d -t topictree 2>/dev/null) ||
		die "cannot make a temporary folder (TMPDIR=${TMPDIR:-/tmp})"
	trap 'rm -f "$tmp/$asset" "$tmp/SHA256SUMS" "$tmp/claude-setup.err"; rmdir "$tmp" 2>/dev/null || :' EXIT
	# A killed install removes its folder too: dash runs no EXIT trap on a signal.
	trap 'exit 1' HUP INT TERM

	if [ -n "$from" ]; then
		say "Reading $asset and SHA256SUMS from $from …"
		cp "$from/$asset" "$tmp/$asset" || die "could not read $from/$asset"
		cp "$from/SHA256SUMS" "$tmp/SHA256SUMS" || die "could not read $from/SHA256SUMS"
	else
		say "Downloading $asset ($version) from $repo …"
		fetch "$base/$asset" "$tmp/$asset" || die "could not download $base/$asset"
		fetch "$base/SHA256SUMS" "$tmp/SHA256SUMS" || die "could not download $base/SHA256SUMS"
	fi
	want=$(awk -v f="$asset" '$2 == f || $2 == "*" f { print $1 }' "$tmp/SHA256SUMS")
	[ -n "$want" ] || die "SHA256SUMS has no line for $asset; nothing installed"
	got=$(sum "$tmp/$asset")
	[ "$got" = "$want" ] || die "$asset does not match its checksum (got $got, want $want); nothing installed"

	mkdir -p "$dir" || die "cannot make $dir"
	chmod 755 "$tmp/$asset"
	cp "$tmp/$asset" "$dir/.$name.new.$$" || die "cannot write in $dir"
	mv -f "$dir/.$name.new.$$" "$dir/$name" || die "cannot put $name in $dir"
	say "Installed $dir/$name: $("$dir/$name" version 2>/dev/null | head -n 1)"
	skill_status=0
	cdir=${CLAUDE_CONFIG_DIR:-${HOME:-}/.claude}
	if [ ! -d "$cdir" ]; then
		say "Claude Code not found ($cdir does not exist); Claude Code skill setup skipped. Run topictree setup claude after installing it (and after topictree init on a new machine)."
	else
		skill_output=$("$dir/$name" setup claude --skills 2>"$tmp/claude-setup.err" </dev/null) || skill_status=$?
		[ -z "$skill_output" ] || say "$skill_output"
	fi
	if [ "$skill_status" -ne 0 ]; then
		say "Claude Code skill setup did not finish. Run topictree setup claude once Claude Code and the store are ready."
	elif [ -s "$tmp/claude-setup.err" ]; then
		cat "$tmp/claude-setup.err"
	fi
	case ":${PATH:-}:" in
	*":$dir:"*) ;;
	*) say "$dir is not on the PATH; add it, for example: export PATH=\"$dir:\$PATH\"" ;;
	esac
}

main "$@"
