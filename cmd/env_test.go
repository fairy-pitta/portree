package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fairy-pitta/portree/internal/config"
)

const envTestConfig = `default_service = "web"

[services.web]
command = "sleep 30"
port_range = { min = 19300, max = 19399 }
proxy_port = 19000

[services.api]
command = "sleep 30"
port_range = { min = 19400, max = 19499 }
proxy_port = 19001

[env]
API_BASE = "${PT_API_URL}/v1"
GREETING = "it's here"
`

func runEnvCmd(t *testing.T, args ...string) (map[string]string, error) {
	t.Helper()
	resetRootCmd()
	var buf bytes.Buffer
	rootCmd.SetOut(&buf)
	t.Cleanup(func() { rootCmd.SetOut(nil) })
	rootCmd.SetArgs(append([]string{"env", "--json"}, args...))
	if err := rootCmd.Execute(); err != nil {
		return nil, err
	}
	var env map[string]string
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("decoding %q: %v", buf.String(), err)
	}
	return env, nil
}

func TestEnvCommandPrintsInjectedVarsForDefaultService(t *testing.T) {
	dir := setupGitRepo(t)
	if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte(envTestConfig), 0o644); err != nil {
		t.Fatal(err)
	}

	env, err := runEnvCmd(t)
	if err != nil {
		t.Fatalf("env: %v", err)
	}
	if env["PT_SERVICE"] != "web" || env["PORT"] == "" || env["PORT"] != env["PT_WEB_PORT"] {
		t.Errorf("PT_SERVICE=%q PORT=%q PT_WEB_PORT=%q, want web service with matching ports",
			env["PT_SERVICE"], env["PORT"], env["PT_WEB_PORT"])
	}
	if env["PT_API_PORT"] == "" {
		t.Error("PT_API_PORT missing")
	}
	slug := env["PT_BRANCH_SLUG"]
	if want := "http://" + slug + ".localhost:19001/v1"; env["API_BASE"] != want {
		t.Errorf("API_BASE = %q, want %q (interpolated)", env["API_BASE"], want)
	}
	if _, ok := env["HOME"]; ok {
		t.Error("inherited environment leaked into output; want only portree-injected vars")
	}

	// Asking again must give the same ports (what `up` would use).
	again, err := runEnvCmd(t)
	if err != nil {
		t.Fatal(err)
	}
	if again["PORT"] != env["PORT"] || again["PT_API_PORT"] != env["PT_API_PORT"] {
		t.Errorf("ports changed between runs: %v vs %v", env, again)
	}
}

func TestEnvCommandWithServiceFlagSelectsThatService(t *testing.T) {
	dir := setupGitRepo(t)
	if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte(envTestConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	env, err := runEnvCmd(t, "--service", "api")
	if err != nil {
		t.Fatal(err)
	}
	if env["PT_SERVICE"] != "api" || env["PORT"] != env["PT_API_PORT"] {
		t.Errorf("PT_SERVICE=%q PORT=%q PT_API_PORT=%q, want api", env["PT_SERVICE"], env["PORT"], env["PT_API_PORT"])
	}
}

func TestEnvCommandWithUnknownServiceListsConfiguredServices(t *testing.T) {
	setupTestRepo(t)
	_, err := runEnvCmd(t, "--service", "nope")
	if err == nil || !strings.Contains(err.Error(), "configured services: web") {
		t.Fatalf("err = %v, want unknown service listing configured services", err)
	}
}

func TestWriteShellExportsRoundTripsThroughShell(t *testing.T) {
	env := map[string]string{"A": "it's", "B": "x y $HOME `id`", "C": ""}
	var buf bytes.Buffer
	if err := writeShellExports(&buf, env); err != nil {
		t.Fatal(err)
	}
	script := buf.String() + `printf '%s|%s|%s' "$A" "$B" "$C"`
	out, err := exec.Command("sh", "-c", script).Output()
	if err != nil {
		t.Fatalf("sh: %v\n%s", err, script)
	}
	if want := "it's|x y $HOME `id`|"; string(out) != want {
		t.Errorf("shell saw %q, want %q", out, want)
	}
}
