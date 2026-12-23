#!/usr/bin/env bash
# Camus on Cloud Run, scaled to zero (see "Cloud Run" in docs/OPERATIONS.md): the image as it is, everything it writes
# in a bucket of Cloud Storage (CAMUS_STORAGE), a service account that may write there and nowhere else, one container
# at a time, and Cloud Scheduler waking the editorial server for the work due at a time (CAMUS_WAKE_TOKEN).
#
#   deploy/cloudrun/cloudrun.sh deploy    # from a checkout of Git: all of it, the image built by Cloud Build
#   deploy/cloudrun/cloudrun.sh prepare   # the bucket and the service account (the button, before the service)
#   deploy/cloudrun/cloudrun.sh finish    # the service on them, the token and the timer of the wake (the button, after)
#
# The button "Run on Google Cloud" (app.json in the root of the repository) builds the image and creates the service
# itself, then calls prepare and finish, with the project, the region and the name of the service in its variables
# (GOOGLE_CLOUD_PROJECT, GOOGLE_CLOUD_REGION, K_SERVICE). Without the first two the script asks for the project and the
# region; the service is "camus" then. Every step may run again: what is there already stays.
set -euo pipefail

# How often Cloud Scheduler wakes the editorial server: a release set for a time goes live at the first wake after it.
wake_schedule="*/5 * * * *"

# How long a request may take, in seconds: Cloud Run ends one after 5 minutes by default, and a publish answers once
# its release is made, which Camus gives 15 minutes beyond publish.wait.
request_timeout=960

die() {
	echo "cloudrun.sh: $*" >&2
	exit 2
}

service=${K_SERVICE:-camus}

# choose asks the question and prints the answer: one of the options, a line each, by its number or by its first word
# (the ID of a project, the name of a region). They are shown in so many columns. Enter takes the preset, and so does a
# run that nobody answers (the end of the input). Where gcloud could list no options, any answer counts.
choose() {
	local question=$1 preset=$2 columns=$3 options=$4 answer found
	[ -z "$options" ] || awk -v columns="$columns" '
		{ printf NR % columns ? "%3d) %-23s" : "%3d) %s\n", NR, $0 }
		END { if (NR % columns) print "" }' <<<"$options" >&2
	while true; do
		printf '%s%s: ' "$question" "${preset:+ [$preset]}" >&2
		if ! read -r answer && [ -z "$answer" ]; then
			echo >&2
			printf '%s' "$preset"
			return
		fi
		answer=${answer:-$preset}
		found=$(awk -v answer="$answer" 'NR == answer || $1 == answer { print $1; exit }' <<<"$options")
		if [ -z "$options" ] || [ "$answer" = "$preset" ]; then
			found=$answer
		fi
		if [ -n "$found" ]; then
			printf '%s' "$found"
			return
		fi
		echo "Please answer with a number of the list or a name in it." >&2
	done
}

# settle finds the project and the region, and the names that follow from them. Where both variables are set, as the
# button sets them, it asks nothing. Otherwise it asks for both and offers what is known: the project of the variable,
# which Cloud Shell sets to the one it is open in, or of gcloud (gcloud config set project …); and the region of the
# variable, of the service where the project has it already, or of gcloud (gcloud config set run/region …).
settle() {
	project=${GOOGLE_CLOUD_PROJECT:-}
	region=${GOOGLE_CLOUD_REGION:-}
	if [ -z "$project" ] || [ -z "$region" ]; then
		[ -n "$project" ] || project=$(gcloud config get-value project 2>/dev/null || true)
		project=$(choose "The project of Google Cloud for Camus" "$project" 1 \
			"$(gcloud projects list --sort-by projectId --format 'value[separator="  "](projectId,name)' || true)")
		[ -n "$project" ] || die "no project: set GOOGLE_CLOUD_PROJECT, or run gcloud config set project <id>"
		# Cloud Run names its regions only to a project that uses it
		gcloud services enable run.googleapis.com --project "$project"
		[ -n "$region" ] || region=$(gcloud run services list --project "$project" \
			--filter "metadata.name=$service" --format 'value(region)' --limit 1 2>/dev/null || true)
		[ -n "$region" ] || region=$(gcloud config get-value run/region 2>/dev/null || true)
		region=$(choose "The region for Camus in $project" "$region" 3 \
			"$(gcloud run regions list --project "$project" --sort-by locationId --format 'value(locationId)' || true)")
		[ -n "$region" ] || die "no region: set GOOGLE_CLOUD_REGION, or run gcloud config set run/region <region>"
	fi
	echo "Camus ($service) in the project $project, region $region"
	# The names of buckets are global: the ID of the project, which is unique, and the name of the service, in the 63
	# characters a name may have. The ID of a service account has 6 to 30.
	bucket=$(printf '%s-%s' "$project" "$service" | tr -c 'a-z0-9.\n-' '-' | cut -c1-63 | sed 's/-*$//')
	account_id=$(printf '%s-run' "$service" | cut -c1-30 | sed 's/-*$//')
	account="$account_id@$project.iam.gserviceaccount.com"
}

# secret prints a random value of so many bytes in hexadecimal, without a character a header or a shell would mind.
secret() {
	od -An -N"$1" -tx1 /dev/urandom | tr -d ' \n'
}

# prepare enables the services of Google Cloud that Camus needs, and creates the bucket and the service account, which
# may read and write the objects of the bucket and nothing else.
prepare() {
	gcloud services enable run.googleapis.com storage.googleapis.com iam.googleapis.com \
		cloudscheduler.googleapis.com --project "$project"
	if ! gcloud storage buckets describe "gs://$bucket" --project "$project" >/dev/null 2>&1; then
		gcloud storage buckets create "gs://$bucket" --project "$project" --location "$region" \
			--uniform-bucket-level-access --public-access-prevention
	fi
	if ! gcloud iam service-accounts describe "$account" --project "$project" >/dev/null 2>&1; then
		gcloud iam service-accounts create "$account_id" --project "$project" \
			--display-name "Camus ($service on Cloud Run)"
	fi
	# A new service account takes a moment before a policy may name it.
	local tries=0
	until gcloud storage buckets add-iam-policy-binding "gs://$bucket" --member "serviceAccount:$account" \
		--role roles/storage.objectAdmin >/dev/null; do
		tries=$((tries + 1))
		[ "$tries" -lt 12 ] || die "the service account $account may not use gs://$bucket"
		sleep 5
	done
	echo "the bucket gs://$bucket, written by $account"
}

# wake makes the job of Cloud Scheduler that wakes the editorial server at url anew, with the token. Not every region
# of Cloud Run has Cloud Scheduler: then the job lies in us-central1.
wake() {
	local url=$1 token=$2 job="$service-wake" location
	for location in "$region" us-central1; do
		if gcloud scheduler jobs describe "$job" --project "$project" --location "$location" >/dev/null 2>&1; then
			gcloud scheduler jobs delete "$job" --project "$project" --location "$location" --quiet
		fi
		if gcloud scheduler jobs create http "$job" --project "$project" --location "$location" \
			--schedule "$wake_schedule" --time-zone UTC --uri "$url/_camus/wake" --http-method POST \
			--headers "Authorization=Bearer $token" --attempt-deadline 180s \
			--description "Wakes Camus ($service) for the work due at a time" >/dev/null; then
			echo "woken by $job in $location: $wake_schedule"
			return
		fi
	done
	die "Cloud Scheduler made no job: the editorial server works only while requests come"
}

# signIn tells where to sign in, and with which password where the environment has it.
signIn() {
	local url=$1
	echo
	echo "Camus runs at $url, its editorial UI at $url/_camus/"
	if [ -n "${CAMUS_ADMIN_PASSWORD:-}" ]; then
		echo "Sign in as ${CAMUS_ADMIN_USER:-admin} with the password $CAMUS_ADMIN_PASSWORD and change it then:"
		echo "the variables of the service create the first administrator only, at the first start."
	fi
}

# finish puts the service the button created on the bucket and the service account, gives it the token of the wake,
# and has Cloud Scheduler wake it. A token of the environment stays; without one it makes one.
finish() {
	local token=${CAMUS_WAKE_TOKEN:-$(secret 32)} url
	gcloud run services update "$service" --project "$project" --region "$region" --quiet \
		--service-account "$account" --max-instances 1 --cpu-boost --timeout "$request_timeout" \
		--update-env-vars "CAMUS_STORAGE=gs://$bucket,CAMUS_WAKE_TOKEN=$token"
	url=${SERVICE_URL:-$(gcloud run services describe "$service" --project "$project" --region "$region" \
		--format 'value(status.url)')}
	wake "$url" "$token"
	signIn "$url"
}

# The repository of Artifact Registry that takes the images, the one gcloud run deploy --source would make as well.
repository=cloud-run-source-deploy

# The folder that deploy uploads to Cloud Build, removed when the script ends.
upload=""
trap '[ -z "$upload" ] || rm -rf "$upload"' EXIT

# stage copies the files Git knows of the checkout at root into a folder of their own, upload, as they are in the
# checkout, changes not yet committed included: a file Git does not know (a configuration of one's own, with keys
# perhaps) never goes to Cloud Build, nor does what Git ignores, and a file Git knows that is gone from the checkout
# stays out. COPYFILE_DISABLE keeps the tar of macOS from packing the extended attributes of a file as a file of its
# own.
stage() {
	local root=$1 file
	upload=$(mktemp -d)
	git -C "$root" ls-files -z | while IFS= read -r -d '' file; do
		if [ -e "$root/$file" ] || [ -L "$root/$file" ]; then
			printf '%s\0' "$file"
		fi
	done | COPYFILE_DISABLE=1 tar -c -f - -C "$root" --null --no-recursion -T - | tar -x -f - -C "$upload"
}

# deploy does all of it from a checkout of Git: Cloud Build builds the image from the files Git knows (see stage) with
# BuildKit (deploy/cloudrun/cloudbuild.yaml; the build of gcloud run deploy --source runs without it, and the
# Dockerfile needs it), into the repository, made where there is none, tagged with the time. A service that has run
# already gets the new image and keeps its settings and its variables; one whose first deploy failed is there too, but
# never had a ready revision, no timer, and a password nobody was told: it is made as a new one.
deploy() {
	local root image ready
	root=$(cd "$(dirname "$0")/../.." && pwd)
	git -C "$root" rev-parse --is-inside-work-tree >/dev/null 2>&1 ||
		die "$root is no checkout of Git, or git is missing: deploy uploads only the files Git knows"
	settle
	stage "$root"
	prepare
	gcloud services enable cloudbuild.googleapis.com artifactregistry.googleapis.com --project "$project"
	if ! gcloud artifacts repositories describe "$repository" --project "$project" --location "$region" \
		>/dev/null 2>&1; then
		gcloud artifacts repositories create "$repository" --project "$project" --location "$region" \
			--repository-format docker
	fi
	image="$region-docker.pkg.dev/$project/$repository/$service:$(date -u +%Y%m%d-%H%M%S)"
	gcloud builds submit "$upload" --project "$project" --config "$upload/deploy/cloudrun/cloudbuild.yaml" \
		--substitutions "_IMAGE=$image"
	ready=$(gcloud run services describe "$service" --project "$project" --region "$region" \
		--format 'value(status.latestReadyRevisionName)' 2>/dev/null || true)
	if [ -n "$ready" ]; then
		gcloud run deploy "$service" --project "$project" --region "$region" --image "$image" --quiet
		return
	fi
	local token password url variables
	token=$(secret 32)
	password=$(secret 16)
	variables="CAMUS_STORAGE=gs://$bucket,CAMUS_WAKE_TOKEN=$token,CAMUS_ADMIN_USER=admin,CAMUS_ADMIN_PASSWORD=$password"
	gcloud run deploy "$service" --project "$project" --region "$region" --image "$image" --quiet \
		--service-account "$account" --allow-unauthenticated --port 8080 --memory 1Gi --cpu 1 \
		--max-instances 1 --cpu-boost --timeout "$request_timeout" --set-env-vars "$variables"
	url=$(gcloud run services describe "$service" --project "$project" --region "$region" --format 'value(status.url)')
	wake "$url" "$token"
	CAMUS_ADMIN_USER=admin CAMUS_ADMIN_PASSWORD=$password signIn "$url"
}

case "${1:-}" in
prepare)
	settle
	prepare
	;;
finish)
	settle
	finish
	;;
deploy) deploy ;;
*) die "usage: $0 deploy | prepare | finish" ;;
esac
