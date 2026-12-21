package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func init() {
	RegisterSection("test_extension")
	RegisterCheck(func(cfg *Config) error { // the program does not run without the HTML of the releases
		var ext testExtension
		if cfg.Section("test_extension", &ext) != nil || ext.Dir != "needs-html" || cfg.PublishHTML() {
			return nil // the tests of the section read it themselves
		}
		return errors.New("publish.html: the program needs it")
	})
}

type testExtension struct {
	Dir      string `yaml:"dir"`
	Interval string `yaml:"interval"`
}

func loadText(t *testing.T, text string) (*Config, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "camus.yaml")
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(file, "")
}

func TestARegisteredSectionIsReadByItsPackage(t *testing.T) {
	cfg, err := loadText(t, "mode: live\npublish: {dir: /tmp/releases}\ntest_extension:\n  dir: /var/x\n  interval: 15m\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Publish.Dir != "/tmp/releases" {
		t.Fatalf("the rest of the configuration is read as before, publish.dir = %q", cfg.Publish.Dir)
	}
	var ext testExtension
	if err := cfg.Section("test_extension", &ext); err != nil {
		t.Fatal(err)
	}
	if ext.Dir != "/var/x" || ext.Interval != "15m" {
		t.Fatalf("section = %+v", ext)
	}
}

func TestASectionIsReadStrictly(t *testing.T) {
	cfg, err := loadText(t, "mode: live\npublish: {dir: /tmp/releases}\ntest_extension:\n  folder: /var/x\n")
	if err != nil {
		t.Fatal(err)
	}
	var ext testExtension
	if err := cfg.Section("test_extension", &ext); err == nil || !strings.Contains(err.Error(), "folder") {
		t.Fatalf("an unknown field of the section is an error, got %v", err)
	}
}

func TestAMissingSectionLeavesTheValue(t *testing.T) {
	cfg, err := loadText(t, "mode: live\npublish: {dir: /tmp/releases}\n")
	if err != nil {
		t.Fatal(err)
	}
	ext := testExtension{Dir: "default"}
	if err := cfg.Section("test_extension", &ext); err != nil || ext.Dir != "default" {
		t.Fatalf("section = %+v, %v", ext, err)
	}
	if err := cfg.Section("unregistered", &ext); err == nil {
		t.Fatal("a section nobody registered cannot be read")
	}
}

func TestASectionNobodyRegisteredIsAnError(t *testing.T) {
	_, err := loadText(t, "mode: live\npublish: {dir: /tmp/releases}\nnobody_reads_this:\n  dir: /var/x\n")
	if err == nil || !strings.Contains(err.Error(), "nobody_reads_this") {
		t.Fatalf("an unknown section is an error, got %v", err)
	}
}

func TestASectionInFlowStyle(t *testing.T) {
	cfg, err := loadText(t, "{mode: live, publish: {dir: /tmp/releases}, test_extension: {dir: /var/x}}\n")
	if err != nil {
		t.Fatal(err)
	}
	var ext testExtension
	if err := cfg.Section("test_extension", &ext); err != nil || ext.Dir != "/var/x" {
		t.Fatalf("section = %+v, %v", ext, err)
	}
}

func TestASectionOfCamusCannotBeRegistered(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("registering a section of Camus itself panics")
		}
	}()
	RegisterSection("publish")
}

func TestAProgramRefusesAConfigurationItDoesNotRunWith(t *testing.T) {
	const needs = "mode: live\npublish: {dir: /tmp/releases%s}\ntest_extension: {dir: needs-html}\n"
	if _, err := loadText(t, fmt.Sprintf(needs, "")); err != nil {
		t.Fatalf("with the HTML on, as by default: %v", err)
	}
	if _, err := loadText(t, fmt.Sprintf(needs, ", html: {enabled: false}")); err == nil ||
		!strings.Contains(err.Error(), "the program needs it") {
		t.Fatalf("the check refuses the configuration: %v", err)
	}
	if _, err := loadText(t, "mode: live\npublish: {dir: /tmp/releases, html: {horizon_days: -1}}\n"+
		"test_extension: {dir: needs-html}\n"); err == nil || strings.Contains(err.Error(), "the program needs it") {
		t.Fatalf("the configuration of Camus is checked first: %v", err)
	}
}
