# The busybox shell for tests/matrix.sh: Alpine's /bin/sh is busybox ash.
# git runs the cases' stores, python3 builds the product page (tt72-site-build)
# and ssh-keygen makes the signing keys S23t in tt23-git-pull-requests-key checks.
FROM alpine:3.23
RUN apk add --no-cache git python3 openssh-keygen
