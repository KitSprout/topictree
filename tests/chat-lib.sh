# The chat cases, for a case's before or after script, which sources this file
# with the store folder's path as $1: stores-lib.sh's HOME and config folders,
# a stand-in assistant program and the chat.yaml that names it.
. "$(dirname "$0")/../../stores-lib.sh"
CHAT_YAML="$XDG_CONFIG_HOME/topictree/chat.yaml"
FAKE="$R/bin/fake-assistant"

# fake_assistant: the stand-in at $FAKE. It prints its arguments, its folder
# (physical and $PWD) and every TopicTree variable it was given; with
# CHAT_FAKE_CONFIRM set it also runs topictree confirm nosuch x; it exits with
# CHAT_FAKE_EXIT (default 0).
fake_assistant() {
	mkdir -p "$R/bin"
	cat >"$FAKE" <<FAKE_EOF
#!/bin/sh
for a in "\$@"; do printf 'arg: %s\n' "\$a"; done
printf 'pwd: %s\n' "\$(pwd -P)"
printf 'PWD: %s\n' "\$PWD"
vars=\$(env | grep -E '^(TOPICTREE_|TT_STORE_DIR=|_TOPICTREE_|TT_COMMAND_PROPOSAL_)' | sort)
printf 'topictree variables: %s\n' "\${vars:-none}"
if [ -n "\${CHAT_FAKE_CONFIRM:-}" ]; then
	sh "$TT" confirm nosuch x 2>&1
	echo "confirm exit: \$?"
fi
exit "\${CHAT_FAKE_EXIT:-0}"
FAKE_EOF
	chmod +x "$FAKE"
}

# chat_yaml <dir> <run>: writes chat.yaml with these values as written.
chat_yaml() {
	mkdir -p "$(dirname "$CHAT_YAML")"
	printf 'dir: %s\nrun: %s\n' "$1" "$2" >"$CHAT_YAML"
}
