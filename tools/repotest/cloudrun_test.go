package repotest

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// cloudRunApp is app.json as the button "Run on Google Cloud" reads it (cmd/cloudshell_open/appfile.go of
// github.com/GoogleCloudPlatform/cloud-run-button), which refuses a key it does not know.
type cloudRunApp struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Repository  string `json:"repository"`
	Env         map[string]struct {
		Description string `json:"description"`
		Value       string `json:"value"`
		Required    *bool  `json:"required"`
		Generator   string `json:"generator"`
		Order       *int   `json:"order"`
	} `json:"env"`
	Options struct {
		AllowUnauthenticated *bool  `json:"allow-unauthenticated"`
		Memory               string `json:"memory"`
		CPU                  string `json:"cpu"`
		Port                 int    `json:"port"`
		HTTP2                *bool  `json:"http2"`
		Concurrency          int    `json:"concurrency"`
		MaxInstances         int    `json:"max-instances"`
	} `json:"options"`
	Hooks map[string]struct {
		Commands []string `json:"commands"`
	} `json:"hooks"`
}

// The button reads app.json: only keys it knows, one container at a time on the port of the image, and hooks that
// call deploy/cloudrun/cloudrun.sh.
func TestTheAppOfCloudRun(t *testing.T) {
	data, err := os.ReadFile("app.json")
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var app cloudRunApp
	if err := decoder.Decode(&app); err != nil {
		t.Fatalf("app.json: %v", err)
	}
	if app.Options.MaxInstances != 1 || app.Options.Port != 8080 {
		t.Errorf("max-instances %d, port %d: one container at a time (the editorial server waits for the lease in "+
			"a second), on the port of the image", app.Options.MaxInstances, app.Options.Port)
	}
	for name, entry := range app.Env {
		if entry.Generator != "" && entry.Value != "" {
			t.Errorf("env %s: a value and a generator, which the button refuses", name)
		}
	}
	for name, want := range map[string]string{
		"precreate": "deploy/cloudrun/cloudrun.sh prepare", "postcreate": "deploy/cloudrun/cloudrun.sh finish",
	} {
		if commands := app.Hooks[name].Commands; len(commands) != 1 || commands[0] != want {
			t.Errorf("the hook %s: %q, want %q", name, commands, want)
		}
	}
	info, err := os.Stat("deploy/cloudrun/cloudrun.sh")
	if err != nil || info.Mode()&0o111 == 0 {
		t.Errorf("deploy/cloudrun/cloudrun.sh is not executable: %v", err)
	}
}

// fakeGcloud is a gcloud that writes each call into log, one line each, and knows of no bucket, service account,
// service or job but those whose describe holds one of the parts of exists (separated by ";"); a service describes
// its address, and its ready revision, except where GCLOUD_NEVER_READY is set. It lists two projects and four regions,
// is set to the project GCLOUD_PROJECT, and has the service in the region GCLOUD_REGION_OF_SERVICE. What builds submit
// would upload it copies into the folder GCLOUD_UPLOAD, where that is set.
const fakeGcloud = `#!/usr/bin/env bash
echo "$*" >> "$GCLOUD_LOG"
case "$*" in
"builds submit "*) [ -z "${GCLOUD_UPLOAD:-}" ] || cp -R "$3/." "$GCLOUD_UPLOAD" ;;
"projects list "*) printf '%s\n' "example-project  Example" "second-project  The second one" ;;
"run regions list "*) printf '%s\n' europe-west1 europe-west3 us-central1 us-east1 ;;
"run services list "*) echo "${GCLOUD_REGION_OF_SERVICE:-}" ;;
"config get-value project") echo "${GCLOUD_PROJECT:-}" ;;
*"describe"*"--format value(status.url)"*) echo "https://camus-abc-ew.a.run.app" ;;
*describe*)
	IFS=';' read -ra parts <<< "$GCLOUD_EXISTS"
	for part in "${parts[@]}"; do case "$*" in *"$part"*)
		case "$*" in *latestReadyRevisionName*) [ -n "${GCLOUD_NEVER_READY:-}" ] || echo camus-00001-abc ;; esac
		exit 0 ;;
	esac; done
	exit 1 ;;
esac
`

// cloudRunEnv is the environment of the tests without the variables of Git, which a hook of Git that runs them sets
// to its own repository.
func cloudRunEnv() []string {
	var env []string
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GIT_") {
			env = append(env, entry)
		}
	}
	return env
}

// writeFileIn writes the file name below the folder root, with the folders it needs.
func writeFileIn(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// runGit runs git in the folder root.
func runGit(t *testing.T, root string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Env = cloudRunEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// cloudRunFolder makes a folder of its own with deploy/cloudrun of this repository in it, and returns it.
func cloudRunFolder(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"cloudrun.sh", "cloudbuild.yaml"} {
		data, err := os.ReadFile(filepath.Join("deploy", "cloudrun", name))
		if err != nil {
			t.Fatal(err)
		}
		writeFileIn(t, root, "deploy/cloudrun/"+name, string(data))
	}
	return root
}

// cloudRunCheckout makes a folder as cloudRunFolder does, a repository of Git with its files in the index: the script
// uploads only the files Git knows.
func cloudRunCheckout(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := cloudRunFolder(t)
	runGit(t, root, "init", "--quiet")
	runGit(t, root, "add", ".")
	return root
}

// cloudRun runs deploy/cloudrun/cloudrun.sh of the folder root with the command and the fake gcloud, the environment
// of the button added, and returns the calls of gcloud, what the script wrote, and how it ended. Nobody answers its
// questions.
func cloudRun(t *testing.T, root, command, exists string, env ...string) ([]string, string, error) {
	t.Helper()
	return cloudRunAnswered(t, root, command, exists, "", env...)
}

// cloudRunAnswered is cloudRun with the answers to the questions of the script, a line each.
func cloudRunAnswered(
	t *testing.T, root, command, exists, answers string, env ...string,
) ([]string, string, error) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gcloud"), []byte(fakeGcloud), 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "gcloud.log")
	cmd := exec.Command("bash", filepath.Join(root, "deploy", "cloudrun", "cloudrun.sh"), command)
	cmd.Env = append(cloudRunEnv(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GCLOUD_LOG="+log, "GCLOUD_EXISTS="+exists, "GOOGLE_CLOUD_PROJECT=example-project",
		"GOOGLE_CLOUD_REGION=europe-west1", "K_SERVICE=camus")
	cmd.Env = append(cmd.Env, env...)
	cmd.Stdin = strings.NewReader(answers)
	out, runErr := cmd.CombinedOutput()
	calls, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return nil, string(out), runErr
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(calls)), "\n"), string(out), runErr
}

// runCloudRun runs the script with the command in a checkout of its own (see cloudRunCheckout) and returns the calls
// of gcloud.
func runCloudRun(t *testing.T, command, exists string, env ...string) []string {
	t.Helper()
	calls, out, err := cloudRun(t, cloudRunCheckout(t), command, exists, env...)
	if err != nil {
		t.Fatalf("cloudrun.sh %s: %v\n%s", command, err, out)
	}
	return calls
}

// called says whether one of the calls holds every part.
func called(calls []string, parts ...string) bool {
	for _, call := range calls {
		all := true
		for _, part := range parts {
			all = all && strings.Contains(call, part)
		}
		if all {
			return true
		}
	}
	return false
}

// What the button calls before and after it creates the service: the bucket and the service account that may write
// there, then the service on them, with a token of its own for the wake and the job of Cloud Scheduler with it.
func TestTheScriptOfCloudRun(t *testing.T) {
	calls := runCloudRun(t, "prepare", "")
	for _, parts := range [][]string{
		{"storage buckets create gs://example-project-camus", "--location europe-west1", "--public-access-prevention"},
		{"iam service-accounts create camus-run", "--project example-project"},
		{"storage buckets add-iam-policy-binding gs://example-project-camus",
			"serviceAccount:camus-run@example-project.iam.gserviceaccount.com", "roles/storage.objectAdmin"},
	} {
		if !called(calls, parts...) {
			t.Errorf("prepare: no call with %q in\n%s", parts, strings.Join(calls, "\n"))
		}
	}
	// what is there already stays
	calls = runCloudRun(t, "prepare", "gs://example-project-camus;camus-run@")
	if called(calls, "buckets create") || called(calls, "service-accounts create") {
		t.Errorf("prepare made the bucket or the account again:\n%s", strings.Join(calls, "\n"))
	}

	calls = runCloudRun(t, "finish", "", "SERVICE_URL=https://camus-xyz-ew.a.run.app")
	token := regexp.MustCompile(`CAMUS_WAKE_TOKEN=([0-9a-f]{64})\b`).FindStringSubmatch(strings.Join(calls, "\n"))
	if token == nil {
		t.Fatalf("finish: no token of 32 random bytes in\n%s", strings.Join(calls, "\n"))
	}
	for _, parts := range [][]string{
		{"run services update camus", "--region europe-west1", "--max-instances 1", "--timeout 960",
			"--service-account camus-run@example-project.iam.gserviceaccount.com",
			"CAMUS_STORAGE=gs://example-project-camus,CAMUS_WAKE_TOKEN=" + token[1]},
		{"scheduler jobs create http camus-wake", "--location europe-west1",
			"--uri https://camus-xyz-ew.a.run.app/_camus/wake", "--http-method POST",
			"--headers Authorization=Bearer " + token[1]},
	} {
		if !called(calls, parts...) {
			t.Errorf("finish: no call with %q in\n%s", parts, strings.Join(calls, "\n"))
		}
	}

	// from a checkout: Cloud Build builds the image into the repository of Artifact Registry, made where there is
	// none, and the service takes it with the variables at once; a job that is there is made anew
	calls = runCloudRun(t, "deploy", "camus-wake")
	image := regexp.MustCompile(`_IMAGE=(europe-west1-docker\.pkg\.dev/example-project/cloud-run-source-deploy/camus:\S+)`).
		FindStringSubmatch(strings.Join(calls, "\n"))
	if image == nil {
		t.Fatalf("deploy: no image in the repository cloud-run-source-deploy built in\n%s", strings.Join(calls, "\n"))
	}
	for _, parts := range [][]string{
		{"artifacts repositories create cloud-run-source-deploy", "--location europe-west1", "--repository-format docker"},
		{"builds submit ", "--config ", "/deploy/cloudrun/cloudbuild.yaml"},
		{"run deploy camus", "--image " + image[1], "--max-instances 1", "--timeout 960", "--allow-unauthenticated",
			"--port 8080",
			"CAMUS_STORAGE=gs://example-project-camus,CAMUS_WAKE_TOKEN=", "CAMUS_ADMIN_USER=admin,CAMUS_ADMIN_PASSWORD="},
		{"scheduler jobs delete camus-wake"},
		{"scheduler jobs create http camus-wake", "--uri https://camus-abc-ew.a.run.app/_camus/wake"},
	} {
		if !called(calls, parts...) {
			t.Errorf("deploy: no call with %q in\n%s", parts, strings.Join(calls, "\n"))
		}
	}
	// gcloud run deploy --source builds without BuildKit, which the Dockerfile needs (see TestTheBuildOfCloudRun)
	if called(calls, "--source") {
		t.Errorf("deploy builds with --source:\n%s", strings.Join(calls, "\n"))
	}
	// a service that is there gets the new image and keeps its variables (the bucket is made where there is none, the
	// repository that is there stays)
	calls = runCloudRun(t, "deploy", "run services describe camus;repositories describe cloud-run-source-deploy")
	if !called(calls, "run deploy camus", "--image europe-west1-docker.pkg.dev/") || called(calls, "--set-env-vars") ||
		!called(calls, "buckets create") || called(calls, "repositories create") {
		t.Errorf("deploy of a service that is there:\n%s", strings.Join(calls, "\n"))
	}
	// a service whose first deploy failed is there, but never ran: it gets its variables and its timer, and the script
	// tells the password
	calls, out, err := cloudRun(t, cloudRunCheckout(t), "deploy", "run services describe camus", "GCLOUD_NEVER_READY=1")
	if err != nil {
		t.Fatalf("cloudrun.sh deploy after a failed one: %v\n%s", err, out)
	}
	password := regexp.MustCompile(`CAMUS_ADMIN_PASSWORD=([0-9a-f]{32})\b`).
		FindStringSubmatch(strings.Join(calls, "\n"))
	if password == nil || !strings.Contains(out, password[1]) || !called(calls, "scheduler jobs create", "camus-wake") {
		t.Errorf("deploy of a service that never ran:\n%s\n%s", strings.Join(calls, "\n"), out)
	}
}

// Without the variables of the button the script asks for the project and the region, from the lists of gcloud: an
// answer is a number or a name, another one is asked again, and Enter takes what is offered, the project gcloud is set
// to and the region the service is in already. Nobody there to answer is an Enter too, and ends the script where
// nothing is offered, before it makes anything.
func TestTheQuestionsOfCloudRun(t *testing.T) {
	root := cloudRunCheckout(t)
	for _, test := range []struct {
		name, answers, project, region string // the project and the region it deploys to; none: it ends with an error
		env                            []string
	}{
		{"by number", "2\n3\n", "second-project", "us-central1", nil},
		{"by name", "second-project\neurope-west3\n", "second-project", "europe-west3", nil},
		{"without the last line end", "1\n4", "example-project", "us-east1", nil},
		{"asked again", "9\nThe\n\n2\nmoon\n1\n", "second-project", "europe-west1", nil},
		{"Enter", "\n\n", "second-project", "europe-west3",
			[]string{"GCLOUD_PROJECT=second-project", "GCLOUD_REGION_OF_SERVICE=europe-west3"}},
		{"the project of Cloud Shell offered", "\n1\n", "second-project", "europe-west1",
			[]string{"GOOGLE_CLOUD_PROJECT=second-project", "GCLOUD_PROJECT=example-project"}},
		{"nobody answers, both known", "", "second-project", "us-east1",
			[]string{"GCLOUD_PROJECT=second-project", "GCLOUD_REGION_OF_SERVICE=us-east1"}},
		{"nobody answers, no project", "", "", "", nil},
		{"nobody answers, no region", "", "", "", []string{"GCLOUD_PROJECT=second-project"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			env := append([]string{"GOOGLE_CLOUD_PROJECT=", "GOOGLE_CLOUD_REGION="}, test.env...)
			calls, out, err := cloudRunAnswered(t, root, "deploy", "", test.answers, env...)
			if test.project == "" {
				if err == nil || !strings.Contains(out, "cloudrun.sh: no ") || called(calls, " create ") {
					t.Errorf("deploy without an answer: %v\n%s\n%s", err, out, strings.Join(calls, "\n"))
				}
				return
			}
			if err != nil {
				t.Fatalf("cloudrun.sh deploy: %v\n%s", err, out)
			}
			if !called(calls, "run deploy camus --project "+test.project+" --region "+test.region+" ") ||
				!called(calls, "buckets create gs://"+test.project+"-camus", "--location "+test.region) {
				t.Errorf("not deployed to %s in %s:\n%s\n%s", test.project, test.region, out, strings.Join(calls, "\n"))
			}
		})
	}

	// the button sets both: no question, and no list
	calls, out, err := cloudRunAnswered(t, root, "prepare", "", "2\n2\n")
	if err != nil || called(calls, " list ") || !called(calls, "buckets create gs://example-project-camus") {
		t.Errorf("prepare with both variables: %v\n%s\n%s", err, out, strings.Join(calls, "\n"))
	}
}

// deploy uploads to Cloud Build only the files Git knows, as they are in the checkout: a configuration of one's own
// beside them, which Git does not know and which may hold keys, never leaves the machine, nor does what Git ignores; a
// file Git knows that is gone from the checkout stays out. Outside a checkout of Git the script uploads nothing.
func TestTheUploadOfCloudRun(t *testing.T) {
	root := cloudRunCheckout(t)
	for name, content := range map[string]string{
		"Dockerfile": "FROM scratch\n", ".gitignore": "data/\n", "notes.txt": "First notes\n", "gone.txt": "Gone\n",
	} {
		writeFileIn(t, root, name, content)
	}
	if err := os.Symlink("notes.txt", filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", ".")
	writeFileIn(t, root, "notes.txt", "Changed notes\n")
	if err := os.Remove(filepath.Join(root, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	writeFileIn(t, root, "configs/local.yaml", "api_key: example-key\n")
	writeFileIn(t, root, "data/drafts.yaml", "title: A draft\n")

	upload := t.TempDir()
	calls, out, err := cloudRun(t, root, "deploy", "", "GCLOUD_UPLOAD="+upload)
	if err != nil {
		t.Fatalf("cloudrun.sh deploy: %v\n%s", err, out)
	}
	if notes, err := os.ReadFile(filepath.Join(upload, "notes.txt")); err != nil || string(notes) != "Changed notes\n" {
		t.Errorf("notes.txt uploaded as %q (%v), not as it is in the checkout", notes, err)
	}
	for _, name := range []string{"Dockerfile", ".gitignore", "deploy/cloudrun/cloudrun.sh"} {
		if _, err := os.Stat(filepath.Join(upload, filepath.FromSlash(name))); err != nil {
			t.Errorf("%s, which Git knows, is not uploaded: %v", name, err)
		}
	}
	if info, err := os.Lstat(filepath.Join(upload, "link.txt")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("link.txt is not uploaded as a link: %v", err)
	}
	for _, name := range []string{"configs", "data", "gone.txt", ".git"} {
		if _, err := os.Lstat(filepath.Join(upload, name)); !os.IsNotExist(err) {
			t.Errorf("%s is uploaded", name)
		}
	}
	source := regexp.MustCompile(`builds submit (\S+)`).FindStringSubmatch(strings.Join(calls, "\n"))
	if source == nil || source[1] == root {
		t.Fatalf("deploy uploads no folder of its own:\n%s", strings.Join(calls, "\n"))
	}
	if _, err := os.Stat(source[1]); !os.IsNotExist(err) {
		t.Errorf("the folder of the upload %s is left behind", source[1])
	}

	plain := cloudRunFolder(t)
	calls, out, err = cloudRun(t, plain, "deploy", "", "GIT_CEILING_DIRECTORIES="+filepath.Dir(plain))
	if err == nil || !strings.Contains(out, "no checkout of Git") || len(calls) > 0 {
		t.Errorf("deploy outside a checkout of Git: %v\n%s\n%s", err, out, strings.Join(calls, "\n"))
	}
}

// Cloud Build builds the image as the pipeline of the images does, with BuildKit: the Dockerfile needs it (the platform
// of the build in FROM --platform=$BUILDPLATFORM, COPY --chmod), and the builder of Docker without it stops at its
// first line.
func TestTheBuildOfCloudRun(t *testing.T) {
	dockerfile, err := os.ReadFile("Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(dockerfile), "$BUILDPLATFORM") && !strings.Contains(string(dockerfile), "--chmod") {
		t.Skip("the Dockerfile needs no BuildKit any more")
	}
	data, err := os.ReadFile("deploy/cloudrun/cloudbuild.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var build struct {
		Steps []struct {
			Name string   `yaml:"name"`
			Env  []string `yaml:"env"`
			Args []string `yaml:"args"`
		} `yaml:"steps"`
		Images []string `yaml:"images"`
	}
	if err := yaml.Unmarshal(data, &build); err != nil {
		t.Fatalf("deploy/cloudrun/cloudbuild.yaml: %v", err)
	}
	if len(build.Steps) != 1 || !slices.Contains(build.Steps[0].Env, "DOCKER_BUILDKIT=1") ||
		!slices.Equal(build.Steps[0].Args, []string{"build", "--tag", "$_IMAGE", "."}) {
		t.Errorf("deploy/cloudrun/cloudbuild.yaml: one step that builds $_IMAGE with BuildKit, not %+v", build.Steps)
	}
	if !slices.Equal(build.Images, []string{"$_IMAGE"}) {
		t.Errorf("deploy/cloudrun/cloudbuild.yaml: pushes %q, not $_IMAGE", build.Images)
	}
}
