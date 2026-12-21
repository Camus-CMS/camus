package config

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// manifest is what the test reads of an object that helm template writes.
type manifest struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Data map[string]string `yaml:"data"`
	Spec struct {
		Template struct {
			Spec struct {
				Containers []chartContainer `yaml:"containers"`
				Volumes    []struct {
					Name      string `yaml:"name"`
					ConfigMap *struct {
						Name string `yaml:"name"`
					} `yaml:"configMap"`
				} `yaml:"volumes"`
			} `yaml:"spec"`
		} `yaml:"template"`
	} `yaml:"spec"`
}

type chartContainer struct {
	Name         string `yaml:"name"`
	VolumeMounts []struct {
		MountPath string `yaml:"mountPath"`
		ReadOnly  bool   `yaml:"readOnly"`
	} `yaml:"volumeMounts"`
}

// The Helm chart (deploy/helm/camus) writes the configurations of the editorial and the live servers itself: each must
// load as Camus reads it, and everything a server writes must lie on a volume of its pod, writable there (the root file
// system is read-only), or in a bucket. Rendered with helm; a machine without it skips the test.
func TestTheConfigurationsOfTheHelmChart(t *testing.T) {
	helm, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm is not installed")
	}
	cases := map[string][]string{
		"default": nil,
		"releases in a bucket": {
			"--set", "persistence.releases.enabled=false", "--set", "config.publish.dir=s3://camus-example/releases",
		},
	}
	for name, values := range cases {
		t.Run(name, func(t *testing.T) {
			args := append([]string{"template", "camus", "../../deploy/helm/camus"}, values...)
			out, err := exec.Command(helm, args...).Output()
			if err != nil {
				var exit *exec.ExitError
				if errors.As(err, &exit) {
					t.Fatalf("helm template: %v\n%s", err, exit.Stderr)
				}
				t.Fatal(err)
			}
			configs, pods := readManifests(t, out)
			if len(pods) != 2 {
				t.Fatalf("%d Deployments, want those of the editorial and the live servers", len(pods))
			}
			for _, pod := range pods {
				checkChartPod(t, pod, configs)
			}
		})
	}
}

func readManifests(t *testing.T, out []byte) (configs map[string]string, pods []manifest) {
	t.Helper()
	configs = map[string]string{}
	decoder := yaml.NewDecoder(bytes.NewReader(out))
	for {
		var object manifest
		err := decoder.Decode(&object)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch object.Kind {
		case "ConfigMap":
			configs[object.Metadata.Name] = object.Data["camus.yaml"]
		case "Deployment":
			pods = append(pods, object)
		}
	}
	return configs, pods
}

// checkChartPod loads the configuration a Deployment mounts, and looks for each folder it names among the volumes of the
// container.
func checkChartPod(t *testing.T, pod manifest, configs map[string]string) {
	t.Helper()
	spec := pod.Spec.Template.Spec
	var configMap string
	for _, volume := range spec.Volumes {
		if volume.Name == "config" && volume.ConfigMap != nil {
			configMap = volume.ConfigMap.Name
		}
	}
	text, ok := configs[configMap]
	if !ok {
		t.Fatalf("%s: no configuration (ConfigMap %q)", pod.Metadata.Name, configMap)
	}
	file := filepath.Join(t.TempDir(), "camus.yaml")
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(file, "")
	if err != nil {
		t.Fatalf("%s: %v\n%s", pod.Metadata.Name, err, text)
	}
	index := slices.IndexFunc(spec.Containers, func(c chartContainer) bool { return c.Name == "camus" })
	if index < 0 {
		t.Fatalf("%s: no container camus", pod.Metadata.Name)
	}
	mounts := spec.Containers[index].VolumeMounts
	// on returns whether dir lies on a volume of the container, and whether that one is writable.
	on := func(dir string) (found, writable bool) {
		dir = path.Join("/", dir) // a relative folder lies below the working directory of the image, /
		for _, mount := range mounts {
			if dir == mount.MountPath || strings.HasPrefix(dir, mount.MountPath+"/") {
				return true, !mount.ReadOnly
			}
		}
		return false, false
	}
	editorial := cfg.Mode == ModeEditorial
	// what the server writes: everything of the editorial server but what the live servers count; the live servers
	// write all but the release store
	writes := map[string]string{"visitors.dir": cfg.Visitors.Dir, "media.variants.dir": cfg.Media.Variants.Dir}
	reads := map[string]string{"publish.dir": cfg.Publish.Dir}
	counts := map[string]string{"search.statistics.dir": cfg.Search.Statistics.Dir, "analytics.dir": cfg.Analytics.Dir}
	if editorial {
		writes["publish.dir"], writes["authz.local.dir"] = cfg.Publish.Dir, cfg.Authz.Local.Dir
		for key, storage := range cfg.privateStorages() {
			writes[key+".dir"] = storage.Dir
		}
		for _, mount := range cfg.Mounts {
			writes["mounts "+mount.Path] = mount.Dir
		}
		reads = counts
	} else {
		for key, dir := range counts {
			writes[key] = dir
		}
	}
	for key, dir := range writes {
		if strings.Contains(dir, "://") {
			continue // a bucket
		}
		if found, writable := on(dir); !found || !writable {
			t.Errorf("%s: %s %q is on no writable volume of the pod", pod.Metadata.Name, key, dir)
		}
	}
	for key, dir := range reads {
		if strings.Contains(dir, "://") {
			continue
		}
		if found, _ := on(dir); !found {
			t.Errorf("%s: %s %q is on no volume of the pod", pod.Metadata.Name, key, dir)
		}
	}
}

// With metrics.enabled the chart has both servers serve their metrics to Prometheus as the services camus-editorial and
// camus-live, and brings the alerts and the dashboards of deploy/monitoring, the same as there.
func TestTheMonitoringOfTheHelmChart(t *testing.T) {
	helm, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm is not installed")
	}
	render := func(values ...string) []map[string]any {
		t.Helper()
		args := append([]string{"template", "camus", "../../deploy/helm/camus"}, values...)
		out, err := exec.Command(helm, args...).Output()
		if err != nil {
			t.Fatalf("helm template: %v", err)
		}
		var objects []map[string]any
		decoder := yaml.NewDecoder(bytes.NewReader(out))
		for {
			var object map[string]any
			if err := decoder.Decode(&object); errors.Is(err, io.EOF) {
				return objects
			} else if err != nil {
				t.Fatal(err)
			}
			if object != nil {
				objects = append(objects, object)
			}
		}
	}
	kinds := func(objects []map[string]any) map[string][]map[string]any {
		out := map[string][]map[string]any{}
		for _, object := range objects {
			kind, _ := object["kind"].(string)
			out[kind] = append(out[kind], object)
		}
		return out
	}
	if off := kinds(render()); len(off["PodMonitor"])+len(off["PrometheusRule"]) > 0 {
		t.Error("without metrics.enabled the chart needs no Prometheus Operator")
	}

	on := kinds(render("--set", "metrics.enabled=true"))
	if len(on["PodMonitor"]) != 1 || !strings.Contains(fmtYAML(t, on["PodMonitor"][0]), "replacement: camus-$1") {
		t.Errorf("one PodMonitor, the services as the jobs: %v", on["PodMonitor"])
	}
	for _, pod := range on["Deployment"] {
		text := fmtYAML(t, pod)
		for _, want := range []string{"name: metrics", "containerPort: 9464", "value: prometheus", "value: 0.0.0.0"} {
			if !strings.Contains(text, want) {
				t.Errorf("%v: %q missing", pod["metadata"], want)
			}
		}
	}

	var alerts struct {
		Groups []struct {
			Rules []struct {
				Alert string `yaml:"alert"`
			} `yaml:"rules"`
		} `yaml:"groups"`
	}
	data, err := os.ReadFile("../../deploy/monitoring/alerts.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(data, &alerts); err != nil {
		t.Fatal(err)
	}
	if len(on["PrometheusRule"]) != 1 {
		t.Fatalf("%d PrometheusRules", len(on["PrometheusRule"]))
	}
	rules := fmtYAML(t, on["PrometheusRule"][0])
	for _, rule := range alerts.Groups[0].Rules {
		if !strings.Contains(rules, "alert: "+rule.Alert+"\n") {
			t.Errorf("the PrometheusRule lacks %s", rule.Alert)
		}
	}

	dashboards := map[string]string{}
	for _, object := range on["ConfigMap"] {
		for file, text := range object["data"].(map[string]any) {
			if strings.HasSuffix(file, ".json") {
				dashboards[file], _ = text.(string)
			}
		}
	}
	for _, file := range []string{"camus.json", "camus-visitors.json"} {
		want, err := os.ReadFile("../../deploy/monitoring/grafana/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(dashboards[file]) != strings.TrimSpace(string(want)) {
			t.Errorf("the dashboard %s of the chart is not that of deploy/monitoring", file)
		}
	}
}

func fmtYAML(t *testing.T, object any) string {
	t.Helper()
	out, err := yaml.Marshal(object)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}
