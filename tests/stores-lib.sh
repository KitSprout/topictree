# Several stores on one machine, for a case's before script, which sources this
# file with the store folder's path as $1: the case gets a HOME and config
# folders of its own in its run folder (its env file names the same ones), and
# these make and register stores there through topictree init, as a machine
# would. The case's own store folder (the runner's) is registered with
# register_store "$1".
R=$(dirname "$1")
TT="$(cd "$(dirname "$0")/../.." && pwd)/bin/topictree"
STORES="$(cd "$(dirname "$0")/../.." && pwd)/stores"
HOME="$R/home"
XDG_CONFIG_HOME="$R/home/Library/Application Support"
APPDATA="$XDG_CONFIG_HOME"
CLAUDE_CONFIG_DIR="$R/claude"
TT_TEST_NOW=2026-11-27T01:30:00Z
TZ=Asia/Taipei
# the short commands' links go in the run folder, not beside the binary
TT_TEST_LINK_DIR="$R/links"
mkdir -p "$TT_TEST_LINK_DIR"
export HOME XDG_CONFIG_HOME APPDATA CLAUDE_CONFIG_DIR TT_TEST_NOW TZ TT_TEST_LINK_DIR
unset TT_STORE_DIR

# register_store <folder> [<more init options>…]: init --dir on a store folder
# that is there already.
register_store() {
	f=$1
	shift
	sh "$TT" init --dir "$f" --host nas "$@" >/dev/null 2>&1
}

# new_store <name> <folder> [<more init options>…]: a store with writes3's
# files and name: <name> (no name: for an empty name), its remote at
# <folder>.git, made and registered by init --dir. With RULES set, the store
# also holds that text as AGENTS.md, named by rules: in its settings; with
# AREA set, its tree also has that top-level value ("<value>: <definition>").
new_store() {
	n=$1
	f=$2
	shift 2
	git init -q --bare -b dev "$f.git" &&
		git init -q -b dev "$f.seed" &&
		cp -RP "$STORES/writes3/." "$f.seed/" &&
		find "$f.seed" -name .keep -type f -exec rm -f {} + &&
		{ [ -z "$n" ] || printf 'name: %s\n' "$n" >>"$f.seed/topictree.yaml"; } &&
		{ [ -z "${AREA:-}" ] || printf -- '- %s\n' "$AREA" >>"$f.seed/lists/area.md"; } &&
		{ [ -z "${RULES:-}" ] || { printf 'rules: AGENTS.md\n' >>"$f.seed/topictree.yaml" && printf '%s\n' "$RULES" >"$f.seed/AGENTS.md"; }; } &&
		git -C "$f.seed" add -A &&
		git -C "$f.seed" -c user.name=seed -c user.email=seed@example.invalid commit -q -m seed &&
		git -C "$f.seed" push -q "$f.git" dev &&
		sh "$TT" init --dir "$f" --host nas --remote "$f.git" --branch dev "$@" >/dev/null 2>&1
}

# unregister_store <name>: takes store <name>'s section out of the config
# file, as if it had never been saved; its folder and links stay.
unregister_store() {
	c="$XDG_CONFIG_HOME/topictree/config"
	awk -v h="[store \"$1\"]" '$0 == h { skip = 1; next } /^\[/ { skip = 0 } !skip' "$c" >"$c.tmp" && mv "$c.tmp" "$c"
}

# config prints TopicTree's config file without its comment lines.
config() {
	grep -v '^#' "$XDG_CONFIG_HOME/topictree/config" 2>/dev/null || echo "no config file lines"
}

# remote_store <name> <bare>: a bare repository holding writes3's files with
# name: <name> (no name: for an empty name) on branch main, for init to clone
# without --dir; nothing is registered.
remote_store() {
	n=$1
	b=$2
	git init -q --bare -b main "$b" &&
		git init -q -b main "$b.seed" &&
		cp -RP "$STORES/writes3/." "$b.seed/" &&
		find "$b.seed" -name .keep -type f -exec rm -f {} + &&
		{ [ -z "$n" ] || printf 'name: %s\n' "$n" >>"$b.seed/topictree.yaml"; } &&
		git -C "$b.seed" add -A &&
		git -C "$b.seed" -c user.name=seed -c user.email=seed@example.invalid commit -q -m seed &&
		git -C "$b.seed" push -q "$b" main
}

# claude_machine <folder>: Claude Code's folder with the full permission
# entries for the case's store: the store saved, the real program linked as
# topictree first on PATH, setup claude run. Not for a case that needs another
# program as topictree: such a case removes the link afterwards.
claude_machine() {
	mkdir -p "$R/claude" &&
		PATH="$TT_TEST_LINK_DIR:/usr/bin:/bin" &&
		export PATH &&
		register_store "$1" &&
		case $(uname -s) in Linux) os=linux ;; Darwin) os=darwin ;; *) os=windows ;; esac &&
		case $(uname -m) in x86_64 | amd64) arch=amd64 ;; *) arch=arm64 ;; esac &&
		ext= &&
		{ [ "$os" != windows ] || ext=.exe; } &&
		ln -s "$(cd "$(dirname "$TT")/../.." && pwd)/bin/topictree-$os-$arch$ext" "$TT_TEST_LINK_DIR/topictree$ext" &&
		sh "$TT" setup claude </dev/null >/dev/null 2>&1
}

# claude_drop <pattern>…: takes the settings file's lines that hold each
# fixed string out; each must have been there.
claude_drop() {
	for p in "$@"; do
		grep -qF -- "$p" "$CLAUDE_CONFIG_DIR/settings.json" || {
			echo "claude_drop: no line of the settings file holds: $p"
			return 1
		}
		grep -vF -- "$p" "$CLAUDE_CONFIG_DIR/settings.json" >"$CLAUDE_CONFIG_DIR/settings.json.bak" &&
			mv "$CLAUDE_CONFIG_DIR/settings.json.bak" "$CLAUDE_CONFIG_DIR/settings.json" || return 1
	done
}
