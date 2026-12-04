# What the checkbox, anchor and modification cases add to the example store
# "write" (tests/cases.sh runs a case's setup script with the copied store's
# path). A case's setup starts with
#   . "$(dirname "$0")/../../write-store-extras.sh"
#   extras "$1"

# extras <store>: a todo page with nested checkboxes, two of one text, a closed
# one and an anchored one; a meter page whose entries are list lines, one of
# them anchored; a second owner; a field that takes several values.
extras() {
	cat >"$1/Tasks/Service the UPS.md" <<'EOF'
---
id: 20261105-090000-nas-0b01
created: 2026-11-05
topic: power
status: waiting
owner: owner
priority: high
---
# Service the UPS

## Steps
- [ ] Check the fan
  - [ ] Review
- [ ] Check the battery
  - [ ] Review
- [x] Book the visit
- [ ] Clean the vents ^v1ab2c

## Log
### 2026-11-06 Called the vendor
They come next week.

### 2026-11-06 Sent the model number
EOF
	cat >"$1/Meters/water.md" <<'EOF'
---
id: 20261105-100000-nas-0e02
---
# Water meter

- 2026-11-01 310 Monthly reading
- 2026-11-01 312 Second look ^w2
- 2026-11-08 318 Weekly reading
EOF
	printf '%s\n' '- amy: A helper.' >>"$1/lists/owner.md"
	printf '%s\n' '# Tags' '' '- rack: In the rack.' '- ups: On the UPS.' '- spare: Kept as a spare.' >"$1/lists/tags.md"
	sed -i.bak 's/^  created: {type: date}$/  created: {type: date}\n  tags: {type: list, many: true, kinds: [device]}/' "$1/topictree.yaml" && rm "$1/topictree.yaml.bak"
}

# stored <store>: a second todo page, written by hand, whose blocked_by names
# a checkbox of the first by its locator id.
stored() {
	cat >"$1/Tasks/Fit the new battery.md" <<'EOF'
---
id: 20261112-090000-nas-0b02
created: 2026-11-12
topic: power
status: waiting
blocked_by: 20261105-090000-nas-0b01/x/58eedc31
---
# Fit the new battery

## Steps

## Log
EOF
}

# route <store> <folder> <what>: the folder's paths entry given one more key,
# such as route "$1" Tasks/ 'route: ask'; a folder without an entry gets one
# under paths:. Format 2's 'kind: archive' is format 3's 'write: frozen'
# (a second entry for the folder would be a settings problem).
route() {
	w=$3
	[ "$w" = "kind: archive" ] && w="write: frozen"
	if grep -q "^  [\"']$2[\"']: {" "$1/topictree.yaml"; then
		sed "s#^  \([\"']\)$2\1: {\(.*\)}\$#  \1$2\1: {\2, $w}#" "$1/topictree.yaml" >"$1/t.tmp" && mv "$1/t.tmp" "$1/topictree.yaml"
	else
		printf '  "%s": {%s}\n' "$2" "$w" >>"$1/topictree.yaml"
	fi
}
