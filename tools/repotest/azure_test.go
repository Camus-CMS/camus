package repotest

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/auth"
)

// armTemplate is what TestTheTemplateOfAzure reads of deploy/azure/azuredeploy.json.
type armTemplate struct {
	Parameters map[string]struct {
		Type         string `json:"type"`
		DefaultValue any    `json:"defaultValue"`
		MinLength    int    `json:"minLength"`
	} `json:"parameters"`
	Variables map[string]any `json:"variables"`
	Resources []struct {
		Type       string          `json:"type"`
		Name       string          `json:"name"`
		Scope      string          `json:"scope"`
		DependsOn  []string        `json:"dependsOn"`
		Properties json.RawMessage `json:"properties"`
	} `json:"resources"`
}

// armApp is what the test reads of the properties of a container app and of a job.
type armApp struct {
	Configuration struct {
		Ingress struct {
			External   bool `json:"external"`
			TargetPort int  `json:"targetPort"`
		} `json:"ingress"`
		Secrets []struct {
			Name string `json:"name"`
		} `json:"secrets"`
		ScheduleTriggerConfig struct {
			CronExpression string `json:"cronExpression"`
		} `json:"scheduleTriggerConfig"`
	} `json:"configuration"`
	Template struct {
		Containers []struct {
			Image string   `json:"image"`
			Args  []string `json:"args"`
			Env   []struct {
				Name      string `json:"name"`
				Value     string `json:"value"`
				SecretRef string `json:"secretRef"`
			} `json:"env"`
		} `json:"containers"`
		Scale *struct {
			MinReplicas int `json:"minReplicas"`
			MaxReplicas int `json:"maxReplicas"`
		} `json:"scale"`
	} `json:"template"`
}

// The template of "Deploy to Azure" cannot be tried without Azure: its expressions name only parameters and variables
// it has and resources it makes; the app sleeps (no replica while nobody visits, one at most), keeps everything in its
// container of Blob Storage, which its identity may use, and the job wakes it with the token both have.
func TestTheTemplateOfAzure(t *testing.T) {
	data, err := os.ReadFile("deploy/azure/azuredeploy.json")
	if err != nil {
		t.Fatal(err)
	}
	var template armTemplate
	if err := json.Unmarshal(data, &template); err != nil {
		t.Fatal(err)
	}
	types := map[string]bool{}
	for _, resource := range template.Resources {
		types[resource.Type] = true
	}
	text := string(data)
	for _, match := range regexp.MustCompile(`(parameters|variables|resourceId)\('([^']+)'`).FindAllStringSubmatch(text, -1) {
		_, parameter := template.Parameters[match[2]]
		_, variable := template.Variables[match[2]]
		known := map[string]bool{"parameters": parameter, "variables": variable, "resourceId": types[match[2]]}
		if !known[match[1]] {
			t.Errorf("%s('%s'): the template has no such one", match[1], match[2])
		}
	}
	for _, expression := range regexp.MustCompile(`"\[[^"]*"`).FindAllString(text, -1) {
		if !strings.HasSuffix(expression, `]"`) || strings.Count(expression, "(") != strings.Count(expression, ")") {
			t.Errorf("an expression that does not close: %s", expression)
		}
	}
	if password := template.Parameters["adminPassword"]; password.Type != "securestring" ||
		password.MinLength != auth.MinPasswordLen {
		t.Errorf("adminPassword: %s, at least %d characters, want a securestring of %d at least", password.Type,
			password.MinLength, auth.MinPasswordLen)
	}
	if schedule, _ := template.Parameters["wakeSchedule"].DefaultValue.(string); len(strings.Fields(schedule)) != 5 {
		t.Errorf("wakeSchedule %q is no expression of cron", schedule)
	}

	var app, job armApp
	for _, resource := range template.Resources {
		switch resource.Type {
		case "Microsoft.App/containerApps":
			err = json.Unmarshal(resource.Properties, &app)
		case "Microsoft.App/jobs":
			err = json.Unmarshal(resource.Properties, &job)
		case "Microsoft.Authorization/roleAssignments":
			role, _ := template.Variables["blobDataContributor"].(string)
			if !strings.Contains(role, "ba92f5b4-2d11-453d-a403-e96b0029c9fe") ||
				!strings.Contains(string(resource.Properties), `"[variables('blobDataContributor')]"`) ||
				!strings.Contains(resource.Scope, "Microsoft.Storage/storageAccounts/") {
				t.Errorf("the role of the app is not Storage Blob Data Contributor on the storage account: %s %s",
					resource.Scope, resource.Properties)
			}
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if scale := app.Template.Scale; scale == nil || scale.MinReplicas != 0 || scale.MaxReplicas != 1 {
		t.Errorf("the scale of the app %+v: none while nobody visits, one at most", scale)
	}
	if ingress := app.Configuration.Ingress; !ingress.External || ingress.TargetPort != 8080 {
		t.Errorf("the ingress %+v: open, to the port of the image", ingress)
	}
	if len(app.Template.Containers) != 1 || len(job.Template.Containers) != 1 {
		t.Fatalf("containers: %d in the app, %d in the job", len(app.Template.Containers),
			len(job.Template.Containers))
	}
	secrets := func(of armApp) map[string]bool {
		names := map[string]bool{}
		for _, secret := range of.Configuration.Secrets {
			names[secret.Name] = true
		}
		return names
	}
	variables := func(of armApp) map[string]string {
		values := map[string]string{}
		for _, variable := range of.Template.Containers[0].Env {
			values[variable.Name] = variable.Value
			if variable.SecretRef != "" {
				values[variable.Name] = "secret " + variable.SecretRef
				if !secrets(of)[variable.SecretRef] {
					t.Errorf("%s names the secret %s, which is not there", variable.Name, variable.SecretRef)
				}
			}
		}
		return values
	}
	appVariables, jobVariables := variables(app), variables(job)
	if !strings.Contains(appVariables["CAMUS_STORAGE"], "azblob://") ||
		appVariables["CAMUS_WAKE_TOKEN"] != "secret wake-token" || jobVariables["CAMUS_WAKE_TOKEN"] != "secret wake-token" ||
		appVariables["CAMUS_ADMIN_PASSWORD"] != "secret admin-password" {
		t.Errorf("the variables of the app %v and of the job %v", appVariables, jobVariables)
	}
	wake := job.Template.Containers[0]
	if len(wake.Args) != 2 || wake.Args[0] != "wake" || !strings.Contains(wake.Args[1], "ingress.fqdn") ||
		wake.Image != app.Template.Containers[0].Image {
		t.Errorf("the job runs %s %q: camus wake at the address of the app, from its image", wake.Image, wake.Args)
	}
	if job.Configuration.ScheduleTriggerConfig.CronExpression != "[parameters('wakeSchedule')]" {
		t.Errorf("the job runs at %q, not at wakeSchedule", job.Configuration.ScheduleTriggerConfig.CronExpression)
	}
}
