package repotest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/goccy/go-yaml"
)

// workflow is what GitHub needs of a workflow to run it at all: what starts it and its jobs, each with its steps.
type workflow struct {
	On   any `yaml:"on"`
	Jobs map[string]struct {
		RunsOn any   `yaml:"runs-on"`
		Steps  []any `yaml:"steps"`
	} `yaml:"jobs"`
}

// Every workflow of GitHub Actions is YAML that GitHub can read. Nothing else reads them before they run on GitHub,
// where one that is not fails at once, on every push, without running a job: two keys of the environment of the agent
// tests on one line (agents.yml) went unnoticed for ten days, until the repository was first pushed there.
func TestTheWorkflowsAreYAMLThatGitHubReads(t *testing.T) {
	files, err := filepath.Glob(".github/workflows/*.yml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflows in .github/workflows: %v", err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var flow workflow
		if err := yaml.Unmarshal(data, &flow); err != nil {
			t.Errorf("%s is no workflow GitHub reads:\n%v", file, err)
			continue
		}
		if flow.On == nil || len(flow.Jobs) == 0 {
			t.Errorf("%s has no trigger (on) or no jobs", file)
		}
		for name, job := range flow.Jobs {
			if job.RunsOn == nil || len(job.Steps) == 0 {
				t.Errorf("%s: the job %s has no runs-on or no steps", file, name)
			}
		}
	}
}
