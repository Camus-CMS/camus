#!/usr/bin/env bash
# Builds the image of Camus for AWS (an AMI, see "An image for AWS" in docs/OPERATIONS.md): the programs for Linux from
# this working tree, the theme Paper and the extension Aurora for the first site, the catalog of the other extensions,
# and the scripts, into a folder of its own; then Packer builds the image from it, with the AWS credentials of the
# environment (AWS_PROFILE, say), in a machine it starts and ends again.
#
#   deploy/aws/build.sh [packer options]        -var region=us-east-1, -var arch=x86_64, -var 'ami_groups=["all"]'
#   deploy/aws/build.sh --stage <folder>        fills the folder only, without Packer
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)

stage="" keep=no arch=arm64
args=()
while [ $# -gt 0 ]; do
	case "$1" in
	--stage)
		stage=$2 keep=yes
		shift 2
		;;
	-var)
		[[ "$2" == arch=* ]] && arch=${2#arch=}
		args+=("$1" "$2")
		shift 2
		;;
	*)
		args+=("$1")
		shift
		;;
	esac
done
case "$arch" in
arm64) goarch=arm64 ;;
x86_64) goarch=amd64 ;;
*) echo "build.sh: arch is arm64 or x86_64" >&2 && exit 2 ;;
esac
if [ -z "$stage" ]; then
	stage=$(mktemp -d)
	trap 'rm -rf "$stage"' EXIT
fi
mkdir -p "$stage/bin" "$stage/seed/themes" "$stage/seed/extensions"

cd "$root"
version=$(git describe --tags --always --dirty 2>/dev/null || echo dev)
echo "Camus $version for linux/$goarch into $stage"
build() { CGO_ENABLED=0 GOOS=linux GOARCH=$goarch go build -trimpath -ldflags="-s -w" "$@"; }
# nodynamic: the encoders of WebP and AVIF built in, as in the image of Docker
build -tags nodynamic -o "$stage/bin/camus" ./cmd/camus
build -o "$stage/bin/camus-ai-openai" ./cmd/camus-ai-openai
build -o "$stage/bin/camus-ai-bedrock" ./cmd/camus-ai-bedrock

rm -rf "$stage/seed/themes/paper" "$stage/seed/extensions/aurora" "$stage/catalog"
cp -R themes/paper "$stage/seed/themes/"
cp -R extensions/aurora "$stage/seed/extensions/"
cp -R catalog "$stage/catalog"
cp LICENSE NOTICE THIRD_PARTY_NOTICES.md "$stage/"
cp "$here/install.sh" "$here/camus-setup" "$here/camus.service" "$stage/"

if [ "$keep" = yes ]; then
	exit 0
fi
packer init "$here/camus.pkr.hcl"
packer build -var "stage=$stage" -var "version=$version" ${args[@]+"${args[@]}"} "$here/camus.pkr.hcl"
