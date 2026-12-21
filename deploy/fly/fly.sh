#!/usr/bin/env bash
# Camus on Fly.io, stopped while nobody visits (see "Fly.io" in docs/OPERATIONS.md): the machine of fly.toml beside
# this script, with a volume for /data, and a second machine that wakes it once an hour, which runs only for that.
#
#   deploy/fly/fly.sh deploy <app> <region>
#
# The first time it creates the app (in the organization FLY_ORG, personal by default), makes up the password of the
# first administrator and the token of the wake as secrets, deploys the machine (fly deploy makes its volume) and adds
# the machine camus-wake, which runs "camus wake" every hour with the image of CAMUS_WAKE_IMAGE. Again, it deploys
# fly.toml anew and keeps the secrets; the machine camus-wake stays as it is (fly deploy leaves machines alone that it
# did not make), or comes back with a new token where it is gone.
set -euo pipefail

die() {
	echo "fly.sh: $*" >&2
	exit 1
}

# secret prints n random bytes in hex, for the password and the token
secret() {
	od -An -N"$1" -tx1 /dev/urandom | tr -d ' \n'
}

here=$(cd "$(dirname "$0")" && pwd)
fly=${FLYCTL:-fly}
wake_image=${CAMUS_WAKE_IMAGE:-ghcr.io/camus-cms/camus:latest}
waker=camus-wake
config=""
trap 'if [[ -n $config ]]; then rm -rf "$config"; fi' EXIT

# waker adds the machine that wakes the app at its address once an hour, with the token
waker() {
	local app=$1 region=$2 token=$3
	"$fly" machine run "$wake_image" wake "https://$app.fly.dev" --app "$app" --name "$waker" --region "$region" \
		--schedule hourly --restart no --vm-memory 256 --env "CAMUS_WAKE_TOKEN=$token"
}

deploy() {
	[[ $# -eq 2 ]] || die "usage: fly.sh deploy <app> <region>"
	local app=$1 region=$2 password="" token=""
	if ! "$fly" status --app "$app" >/dev/null 2>&1; then
		"$fly" apps create "$app" --org "${FLY_ORG:-personal}"
		password=$(secret 16)
		token=$(secret 32)
		"$fly" secrets set --stage --app "$app" CAMUS_ADMIN_USER=admin "CAMUS_ADMIN_PASSWORD=$password" \
			"CAMUS_WAKE_TOKEN=$token"
	elif ! "$fly" machine list --app "$app" | grep -qw "$waker"; then
		# the token of the server cannot be read back: the waker that is missing comes with a new one
		token=${CAMUS_WAKE_TOKEN:-$(secret 32)}
		"$fly" secrets set --stage --app "$app" "CAMUS_WAKE_TOKEN=$token"
	fi

	# fly.toml names neither the app nor its region: a copy with both
	config=$(mktemp -d)
	{
		printf 'app = "%s"\nprimary_region = "%s"\n\n' "$app" "$region"
		cat "$here/fly.toml"
	} >"$config/fly.toml"
	"$fly" deploy "$config" --config "$config/fly.toml" --app "$app" --ha=false

	if [[ -n $token ]]; then
		waker "$app" "$region" "$token"
	fi
	echo
	echo "Camus runs at https://$app.fly.dev/, the editorial UI at https://$app.fly.dev/_camus/"
	if [[ -n $password ]]; then
		echo "Sign in as admin with the password $password (the secrets create the first administrator only, at the"
		echo "first start; fly secrets unset CAMUS_ADMIN_PASSWORD takes it away afterwards)."
	fi
}

case "${1:-}" in
deploy)
	shift
	deploy "$@"
	;;
*) die "usage: fly.sh deploy <app> <region>" ;;
esac
