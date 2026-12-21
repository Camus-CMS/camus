#!/bin/sh
# The start of the image for the platforms (the target platform of the Dockerfile, see "Platforms" in
# docs/OPERATIONS.md): Render, Fly.io and Railway mount the volume at /data as root's, where Camus, which runs as the
# user nonroot (65532), could not write. Started as root, the script gives everything in /data that belongs to someone
# else to that user, at every start (a command run as root in a shell of the platform leaves files of root behind),
# and then runs Camus as it, with the arguments it got: the server, or a command (/camus-entrypoint user list). Camus
# itself never runs as root; started as another user, the script only runs it.
set -eu

camus_user=65532
data_dir=/data

if [ "$(id -u)" -ne 0 ]; then
	exec /camus "$@"
fi
mkdir -p "$data_dir"
find "$data_dir" \( ! -uid "$camus_user" -o ! -gid "$camus_user" \) -exec chown -h "$camus_user:$camus_user" {} +
# no groups of root, no capabilities to inherit, and no program with setuid can give any back
exec setpriv --reuid="$camus_user" --regid="$camus_user" --clear-groups --inh-caps=-all --no-new-privs /camus "$@"
