# Sourced by test.sh and cases.sh.
# On macOS, /usr/bin/git is a shim that looks up the developer tools on every
# call, and the suites call git about eighty times per case. When that shim is
# the git found, the selected developer tools' own folder goes on PATH just
# before /usr/bin: its git (and the other shims' programs) run directly, and
# what comes earlier on PATH still wins. (A link to that git, or a script that
# runs it, would not do: a link does not find its templates, a script costs
# about as much as the shim.)
if [ "$(uname -s 2>/dev/null)" = Darwin ] && [ "$(command -v git)" = /usr/bin/git ]; then
	fast_git=$(xcrun --find git 2>/dev/null) || fast_git=
	fast_git=${fast_git%/git}
	case :$PATH: in
	*:/usr/bin:*)
		if [ -n "$fast_git" ] && [ "$fast_git" != /usr/bin ] && [ -x "$fast_git/git" ]; then
			# Split at the first /usr/bin; empty entries (the current folder) stay.
			fast_path=:$PATH:
			fast_path="${fast_path%%:/usr/bin:*}:$fast_git:/usr/bin:${fast_path#*:/usr/bin:}"
			fast_path=${fast_path#:}
			PATH=${fast_path%:}
			export PATH
			unset fast_path
		fi
		;;
	esac
	unset fast_git
fi
