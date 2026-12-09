# The busybox shell for tests/matrix.sh: Alpine's /bin/sh is busybox ash.
# git runs the cases' stores, python3 builds the product page (test.sh S72)
# and ssh-keygen makes the signing keys test.sh S23t checks.
FROM alpine:3.23
RUN apk add --no-cache git python3 openssh-keygen
