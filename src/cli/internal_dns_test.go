package cli

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/schollz/croc/v11/internal/cli"
	"github.com/schollz/croc/v11/src/models"
	"github.com/stretchr/testify/require"
)

func internalDNSApp(t *testing.T, configDir string, saved bool) (*cli.App, string) {
	t.Helper()
	old := models.INTERNAL_DNS
	t.Cleanup(func() { models.INTERNAL_DNS = old })
	t.Setenv("CROC_CONFIG_DIR", configDir)
	t.Setenv("CROC_DO_CHECK", "0")
	t.Setenv("CROC_SECRET", "1234-internal-dns-test")
	t.Setenv("CROC_STORE_TOKEN", "")
	marker := filepath.Join(configDir, "internal-dns")
	if saved {
		require.NoError(t, os.WriteFile(marker, nil, 0o600))
	}
	app := newApp()
	app.Writer, app.ErrWriter = io.Discard, io.Discard
	return app, marker
}

func checkDNSMarker(t *testing.T, marker string, saved bool) {
	t.Helper()
	info, err := os.Stat(marker)
	if !saved {
		require.ErrorIs(t, err, os.ErrNotExist)
		return
	}
	require.NoError(t, err)
	if runtime.GOOS != "windows" {
		require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}
}

var internalDNSCases = []struct {
	name                      string
	flags                     []string
	saved, enabled, wantSaved bool
}{
	{name: "default"},
	{name: "saved", saved: true, enabled: true, wantSaved: true},
	{name: "one-time enable", flags: []string{"--internal-dns"}, enabled: true},
	{name: "one-time disable", flags: []string{"--internal-dns=false"}, saved: true, wantSaved: true},
	{name: "remember defaults", flags: []string{"--remember"}},
	{name: "reset", flags: []string{"--remember"}, saved: true},
	{name: "single dash", flags: []string{"-internal-dns=true", "-remember=true"}, enabled: true, wantSaved: true},
	{name: "enable first", flags: []string{"--internal-dns", "--remember"}, enabled: true, wantSaved: true},
	{name: "enable last", flags: []string{"--remember", "--internal-dns"}, enabled: true, wantSaved: true},
	{name: "disable first", flags: []string{"--internal-dns=false", "--remember"}, saved: true},
	{name: "disable last", flags: []string{"--remember", "--internal-dns=false"}, saved: true},
}

func TestInternalDNSResolution(t *testing.T) {
	for _, tt := range internalDNSCases {
		t.Run(tt.name, func(t *testing.T) {
			app, marker := internalDNSApp(t, t.TempDir(), tt.saved)
			// Parsing sets the resolver before the action, without writing config.
			app.Command("send").Action = func(*cli.Context) error {
				require.Equal(t, tt.enabled, models.INTERNAL_DNS)
				return nil
			}
			args := append([]string{"croc"}, tt.flags...)
			// Flag-like filenames after -- must have no effect.
			require.NoError(t, app.Run(append(args, "send", "--", "--remember", "--internal-dns")))
			checkDNSMarker(t, marker, tt.saved)
		})
	}
}

func TestInternalDNSIgnoresWorkingDirectoryWithoutConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	app, _ := internalDNSApp(t, "", true)
	app.Command("send").Action = func(*cli.Context) error { return nil }
	require.NoError(t, app.Run([]string{"croc", "send"}))
	require.False(t, models.INTERNAL_DNS)
}

func TestInternalDNSPersistence(t *testing.T) {
	file := filepath.Join(t.TempDir(), "payload.txt")
	require.NoError(t, os.WriteFile(file, []byte("data"), 0o600))
	for _, mode := range []struct {
		name string
		args []string
	}{
		{"send", []string{"send", "--no-local", file}},
		{"receive", nil},
	} {
		for _, tt := range internalDNSCases {
			t.Run(mode.name+"/"+tt.name, func(t *testing.T) {
				t.Chdir(t.TempDir())
				app, marker := internalDNSApp(t, t.TempDir(), tt.saved)
				// Both commands save before dialing. Keep the connection on loopback.
				args := append([]string{"croc"}, tt.flags...)
				args = append(args, "--yes", "--ignore-stdin", "--disable-clipboard",
					"--relay", "127.0.0.1:1", "--ip", "127.0.0.1:1")
				require.Error(t, app.Run(append(args, mode.args...)))
				require.Equal(t, tt.enabled, models.INTERNAL_DNS)
				checkDNSMarker(t, marker, tt.wantSaved)
			})
		}
	}
}

func TestInternalDNSRejectedAndHelpCommandsPreserveSavedMarker(t *testing.T) {
	for _, tt := range []struct {
		name    string
		saved   bool
		args    []string
		wantErr string
	}{
		{"unknown flag", true, []string{"--unknown-option"}, "unknown-option"},
		{"unknown flag with DNS", false, []string{"--internal-dns", "--unknown-option"}, "unknown-option"},
		{"unknown send flag", true, []string{"send", "--unknown-option"}, "unknown-option"},
		{"missing file", true, []string{"--ignore-stdin", "--relay", "127.0.0.1:1", "send"}, "must specify file"},
		{"invalid transport", true, []string{"--ignore-stdin", "send", "--transport", "bogus", "file.txt"}, "invalid transport"},
		{"invalid pake", true, []string{"--pake", "bogus"}, "invalid"},
		{"help", true, []string{"--help"}, ""},
		{"help with DNS", false, []string{"--internal-dns", "--help"}, ""},
		{"send help", true, []string{"send", "--help"}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app, marker := internalDNSApp(t, t.TempDir(), tt.saved)
			err := app.Run(append([]string{"croc", "--remember"}, tt.args...))
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			checkDNSMarker(t, marker, tt.saved)
		})
	}
}

func TestReceiveRememberInternalDNSWithOutFlagAndRelativeConfigDir(t *testing.T) {
	baseDir := t.TempDir()
	outDir := t.TempDir()
	t.Chdir(baseDir)
	app, marker := internalDNSApp(t, "rel-config", false)
	err := app.Run([]string{
		"croc", "--remember", "--internal-dns", "--yes", "--ignore-stdin", "--disable-clipboard",
		"--out", outDir, "--relay", "127.0.0.1:1", "--ip", "127.0.0.1:1",
	})
	require.Error(t, err)
	require.True(t, models.INTERNAL_DNS)
	require.FileExists(t, filepath.Join(baseDir, "rel-config", "receive.json"))
	checkDNSMarker(t, filepath.Join(baseDir, marker), true)
	require.NoDirExists(t, filepath.Join(outDir, "rel-config"))
}
