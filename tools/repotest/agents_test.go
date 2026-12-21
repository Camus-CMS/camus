package repotest

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/goccy/go-yaml"
)

// What the repository offers coding agents: llms.txt names the documents and the skills, and the skills in skills/
// keep to the open format of Agent Skills (agentskills.io), which Claude Code and the other agents that read skills
// share, so that an agent can find and load each of them. The plugin of Claude Code that brings them, and the
// marketplace of the repository that offers it, name every skill.

const skillsDir = "skills"

var (
	llmsLink  = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	skillName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

// skillFolders are the folders below skills/ that hold a SKILL.md.
func skillFolders(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(skillsDir)
	if err != nil {
		t.Fatal(err)
	}
	var folders []string
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if _, err := os.Stat(filepath.Join(skillsDir, entry.Name(), "SKILL.md")); err != nil {
			t.Errorf("%s/%s holds no SKILL.md", skillsDir, entry.Name())
			continue
		}
		folders = append(folders, entry.Name())
	}
	if len(folders) == 0 {
		t.Fatal("no skills")
	}
	return folders
}

// llms.txt links to files that are there, and names every English document of the repository and every skill: a new
// document or skill that it leaves out is one that agents do not find.
func TestLLMsTxtNamesEveryDocumentAndSkill(t *testing.T) {
	data, err := os.ReadFile("llms.txt")
	if err != nil {
		t.Fatal(err)
	}
	linked := map[string]bool{}
	for _, match := range llmsLink.FindAllStringSubmatch(string(data), -1) {
		target := match[1]
		if strings.Contains(target, "://") {
			continue
		}
		target = path.Clean(strings.SplitN(target, "#", 2)[0])
		if _, err := os.Stat(target); err != nil {
			t.Errorf("llms.txt links to %s, which is not there", target)
		}
		linked[target] = true
	}
	wanted := []string{
		"README.md", "CONTRIBUTING.md", "GOVERNANCE.md", "CODE_OF_CONDUCT.md", "SECURITY.md", "CHANGELOG.md", "CLAUDE.md",
		path.Join(skillsDir, "README.md"),
	}
	documents, err := filepath.Glob("docs/*.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, document := range documents {
		if !strings.HasSuffix(document, ".de.md") {
			wanted = append(wanted, document)
		}
	}
	for _, folder := range skillFolders(t) {
		wanted = append(wanted, path.Join(skillsDir, folder, "SKILL.md"))
	}
	for _, name := range wanted {
		if !linked[name] {
			t.Errorf("llms.txt does not name %s", name)
		}
	}
}

// skillHead is the frontmatter of a SKILL.md, as far as the format of Agent Skills defines it.
type skillHead struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

// Every skill has the frontmatter the format asks for: a name that is the name of its folder (lowercase letters,
// digits and single hyphens, at most 64 characters) and a description of at most 1,024 characters, which is all an
// agent reads before it loads the skill. Its text stays below 500 lines, so that it is read whole.
func TestTheSkillsKeepToTheFormatOfAgentSkills(t *testing.T) {
	for _, folder := range skillFolders(t) {
		file := path.Join(skillsDir, folder, "SKILL.md")
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		rest, found := strings.CutPrefix(text, "---\n")
		head, body, closed := strings.Cut(rest, "\n---\n")
		if !found || !closed {
			t.Errorf("%s starts with no frontmatter between two lines of ---", file)
			continue
		}
		var parsed skillHead
		if err := yaml.Unmarshal([]byte(head), &parsed); err != nil {
			t.Errorf("%s: the frontmatter is no YAML: %v", file, err)
			continue
		}
		if parsed.Name != folder || !skillName.MatchString(parsed.Name) || len(parsed.Name) > 64 {
			t.Errorf("%s is named %q: the name of its folder, in lowercase letters, digits and hyphens", file,
				parsed.Name)
		}
		if length := utf8.RuneCountInString(strings.TrimSpace(parsed.Description)); length == 0 || length > 1024 {
			t.Errorf("%s has a description of %d characters, not 1 to 1,024", file, length)
		}
		if lines := strings.Count(body, "\n"); lines >= 500 {
			t.Errorf("%s has %d lines: keep a skill below 500, the details in files beside it", file, lines)
		}
	}
}

// The plugin of Claude Code in skills/ names every skill, and the marketplace of the repository offers it under the
// name of its manifest, as `/plugin install camus@camus` installs it.
func TestThePluginOfTheSkillsNamesEverySkill(t *testing.T) {
	var plugin struct {
		Name   string   `json:"name"`
		Skills []string `json:"skills"`
	}
	readJSON(t, path.Join(skillsDir, ".claude-plugin", "plugin.json"), &plugin)
	var listed []string
	for _, skill := range plugin.Skills {
		listed = append(listed, path.Clean(skill))
	}
	for _, folder := range skillFolders(t) {
		if !slices.Contains(listed, folder) {
			t.Errorf("skills/.claude-plugin/plugin.json does not name the skill %s", folder)
		}
	}
	var marketplace struct {
		Name    string `json:"name"`
		Plugins []struct {
			Name   string `json:"name"`
			Source string `json:"source"`
		} `json:"plugins"`
	}
	readJSON(t, path.Join(".claude-plugin", "marketplace.json"), &marketplace)
	offered := false
	for _, entry := range marketplace.Plugins {
		if entry.Source == "./"+skillsDir {
			offered = entry.Name == plugin.Name
		}
	}
	if marketplace.Name == "" || !offered {
		t.Errorf("the marketplace %q does not offer ./%s as the plugin %q", marketplace.Name, skillsDir, plugin.Name)
	}
}

// readJSON reads a file of JSON into value.
func readJSON(t *testing.T, name string, value any) {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, value); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}
