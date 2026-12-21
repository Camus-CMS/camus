package config

import (
	"fmt"
	"os"
	"strings"
)

// Secret reads a secret of the configuration, which never stands in the configuration itself: from the variable of the
// environment that env names, or from the file that file names, one of them. A file suits a Secret of Kubernetes
// mounted as a volume, or a credential of systemd (LoadCredential); spaces and the end of the line around the secret do
// not count. setting names both without _env and _file, for the messages ("live.notify.token"). Without either the
// secret is "": whether it is required, the caller says (see CheckSecret).
func Secret(setting, env, file string) (string, error) {
	switch {
	case env != "" && file != "":
		return "", fmt.Errorf("%s_env and %s_file exclude each other", setting, setting)
	case env != "":
		if value := strings.TrimSpace(os.Getenv(env)); value != "" {
			return value, nil
		}
		return "", fmt.Errorf("%s_env: the environment variable %s is empty or not set", setting, env)
	case file != "":
		b, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("%s_file: %w", setting, err)
		}
		if value := strings.TrimSpace(string(b)); value != "" {
			return value, nil
		}
		return "", fmt.Errorf("%s_file: %s is empty", setting, file)
	}
	return "", nil
}

// CheckSecret checks the settings of a secret (see Secret) when the configuration is loaded: not both, the name of a
// variable that can be one, and one of them where the secret is required. Whether the variable is set or the file can
// be read, the server finds out when it reads the secret.
func CheckSecret(setting, env, file string, required bool) error {
	switch {
	case env != "" && file != "":
		return fmt.Errorf("%s_env and %s_file exclude each other", setting, setting)
	case env != "" && (!envPattern.MatchString(env) || strings.HasSuffix(env, "*")):
		return fmt.Errorf("%s_env: %q is no name of an environment variable", setting, env)
	case required && env == "" && file == "":
		return fmt.Errorf("%s: required, from a file (%s_file) or the environment (%s_env); never in the "+
			"configuration itself", setting, setting, setting)
	}
	return nil
}
