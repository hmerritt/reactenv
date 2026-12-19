package command

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hmerritt/reactenv/version"
	"github.com/stretchr/testify/require"
)

// Run the CLI in a child process so it can parse its own flags and call os.Exit.
func TestMain(m *testing.M) {
	if os.Getenv("REACTENV_TEST_CLI") == "1" {
		Run()
		return
	}
	os.Exit(m.Run())
}

func runCLI(t *testing.T, args ...string) (string, int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], args...)
	cmd.Env = append(os.Environ(), "REACTENV_TEST_CLI=1", "NO_COLOR=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		var exitErr *exec.ExitError
		require.ErrorAs(t, err, &exitErr)
		return string(output), exitErr.ExitCode()
	}
	return string(output), 0
}

func TestCLIHelp(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"Root", nil, []string{"Usage:", "reactenv", "run", "--version"}},
		{"Run", []string{"run", "--help"}, []string{"reactenv run PATH", "--match", "glob:", "regex:"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			output, code := runCLI(t, tt.args...)
			require.Equal(t, 0, code, output)
			for _, fragment := range tt.want {
				require.Contains(t, output, fragment)
			}
		})
	}
}

func TestCLIVersion(t *testing.T) {
	output, code := runCLI(t, "--version")
	require.Equal(t, 0, code, output)
	require.Equal(t, version.GetVersion().VersionNumber(), strings.TrimSpace(output))
}

func TestCLIMatchFlag(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "nested"), 0755))
	target := filepath.Join(dir, "nested", "app.mjs")
	ignored := filepath.Join(dir, "app.js")
	const original = `const api = "__reactenv.API_URL";`
	writeFile(t, target, original)
	writeFile(t, ignored, original)
	t.Setenv("API_URL", "https://example.com")

	output, code := runCLI(t, "run", "--match", "glob:**/*.mjs", dir)
	require.Equal(t, 0, code, output)
	require.Equal(t, `const api = "https://example.com";`, readFile(t, target))
	require.Equal(t, original, readFile(t, ignored))
}

func TestCLIErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"UnknownFlag", []string{"--unknown"}, "unknown flag: --unknown"},
		{"MissingPath", []string{"run", "missing"}, "File PATH 'missing' does not exist"},
		{"InvalidRegex", []string{"run", "--match", "regex:[", "."}, "File match pattern 'regex:[' is not valid"},
		{"InvalidGlob", []string{"run", "--match", "glob:[", "."}, "File match pattern 'glob:[' is not valid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			const original = `const api = "__reactenv.API_URL";`
			writeFile(t, "app.js", original)
			t.Setenv("API_URL", "https://example.com")

			output, code := runCLI(t, tt.args...)
			require.Equal(t, 1, code, output)
			require.Contains(t, output, tt.want)
			require.Equal(t, original, readFile(t, "app.js"))
		})
	}
}
