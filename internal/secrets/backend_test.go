package secrets

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/99designs/keyring"
)

func TestParseBackend(t *testing.T) {
	tests := []struct {
		value, goos string
		want        keyring.BackendType
		wantErr     string
	}{
		{value: "", goos: "linux", want: keyring.InvalidBackend},
		{value: "auto", goos: "darwin", want: keyring.InvalidBackend},
		{value: " Auto ", goos: "windows", want: keyring.InvalidBackend},
		{value: "file", goos: "windows", want: keyring.FileBackend},
		{value: "FILE", goos: "freebsd", want: keyring.FileBackend},
		{value: "keychain", goos: "darwin", want: keyring.KeychainBackend},
		{value: "secret-service", goos: "linux", want: keyring.SecretServiceBackend},
		{value: "kwallet", goos: "linux", want: keyring.KWalletBackend},
		{value: "wincred", goos: "windows", want: keyring.WinCredBackend},
		{value: "pass", goos: "darwin", want: keyring.PassBackend},
		{value: "pass", goos: "freebsd", want: keyring.PassBackend},
		{value: "keychain", goos: "linux", wantErr: "is not supported on Linux; that backend is only available on macOS"},
		{value: "secret-service", goos: "darwin", wantErr: "only available on Linux"},
		{value: "wincred", goos: "linux", wantErr: "only available on Windows"},
		{value: "pass", goos: "windows", wantErr: "not supported on Windows"},
		{value: "keyctl", goos: "linux", wantErr: `unknown MOG_KEYRING_BACKEND value "keyctl"`},
		{value: "gnome", goos: "linux", wantErr: "use one of: auto, keychain, secret-service, kwallet, wincred, pass, file"},
	}
	for _, tc := range tests {
		got, err := parseBackend(tc.value, tc.goos)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("parseBackend(%q, %s) error = %v, want it to contain %q", tc.value, tc.goos, err, tc.wantErr)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("parseBackend(%q, %s) = %q, %v; want %q", tc.value, tc.goos, got, err, tc.want)
		}
	}
}

func env(vars map[string]string) func(string) string {
	return func(key string) string { return vars[key] }
}

var linuxBackends = []keyring.BackendType{
	keyring.SecretServiceBackend, keyring.KWalletBackend, keyring.KeyCtlBackend, keyring.PassBackend, keyring.FileBackend,
}

func TestSelectBackendsNamedBackendIsTheOnlyChoice(t *testing.T) {
	sel, err := selectBackends("secret-service", "linux", env(nil), linuxBackends)
	if err != nil {
		t.Fatalf("selectBackends: %v", err)
	}
	if sel.requested != keyring.SecretServiceBackend || !slices.Equal(sel.allowed, []keyring.BackendType{keyring.SecretServiceBackend}) {
		t.Fatalf("selection = %+v, want only secret-service", sel)
	}
}

func TestSelectBackendsNamedBackendMustBeAvailable(t *testing.T) {
	tests := []struct {
		value, goos string
		available   []keyring.BackendType
		wantErr     string
	}{
		{"keychain", "darwin", []keyring.BackendType{keyring.PassBackend, keyring.FileBackend}, "built without cgo"},
		{"secret-service", "linux", []keyring.BackendType{keyring.PassBackend, keyring.FileBackend}, "no D-Bus session bus"},
		{"pass", "linux", []keyring.BackendType{keyring.FileBackend}, "not available on this system"},
	}
	for _, tc := range tests {
		_, err := selectBackends(tc.value, tc.goos, env(nil), tc.available)
		if err == nil || !strings.Contains(err.Error(), "MOG_KEYRING_BACKEND="+tc.value) || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("selectBackends(%q) error = %v, want MOG_KEYRING_BACKEND=%s and %q", tc.value, err, tc.value, tc.wantErr)
		}
	}
}

func TestSelectBackendsAutoSkipsDBusWithoutASession(t *testing.T) {
	for _, addr := range []string{"", "disabled:"} {
		sel, err := selectBackends("auto", "linux", env(map[string]string{"DBUS_SESSION_BUS_ADDRESS": addr}), linuxBackends)
		if err != nil {
			t.Fatalf("selectBackends: %v", err)
		}
		want := []keyring.BackendType{keyring.PassBackend, keyring.FileBackend}
		if !slices.Equal(sel.allowed, want) {
			t.Errorf("DBUS_SESSION_BUS_ADDRESS=%q: allowed = %v, want %v", addr, sel.allowed, want)
		}
		if len(sel.skipped) != 2 || !strings.HasPrefix(sel.skipped[0], "secret-service: skipped because DBUS_SESSION_BUS_ADDRESS") {
			t.Errorf("DBUS_SESSION_BUS_ADDRESS=%q: skipped = %q, want secret-service and kwallet", addr, sel.skipped)
		}
	}
}

func TestSelectBackendsAutoUsesDBusWithASession(t *testing.T) {
	sel, err := selectBackends("", "linux",
		env(map[string]string{"DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/user/1000/bus"}), linuxBackends)
	if err != nil {
		t.Fatalf("selectBackends: %v", err)
	}
	want := []keyring.BackendType{keyring.SecretServiceBackend, keyring.KWalletBackend, keyring.PassBackend, keyring.FileBackend}
	if !slices.Equal(sel.allowed, want) || len(sel.skipped) != 0 {
		t.Fatalf("selection = %+v, want allowed %v and nothing skipped", sel, want)
	}
}

func TestSelectBackendsAutoTriesOnlyThePlatformBackend(t *testing.T) {
	tests := []struct {
		goos      string
		available []keyring.BackendType
		want      []keyring.BackendType
		skipped   int
	}{
		{"darwin", []keyring.BackendType{keyring.KeychainBackend, keyring.PassBackend, keyring.FileBackend},
			[]keyring.BackendType{keyring.KeychainBackend, keyring.FileBackend}, 0},
		{"darwin", []keyring.BackendType{keyring.PassBackend, keyring.FileBackend},
			[]keyring.BackendType{keyring.FileBackend}, 1},
		{"windows", []keyring.BackendType{keyring.WinCredBackend, keyring.FileBackend},
			[]keyring.BackendType{keyring.WinCredBackend, keyring.FileBackend}, 0},
		{"freebsd", []keyring.BackendType{keyring.PassBackend, keyring.FileBackend},
			[]keyring.BackendType{keyring.PassBackend, keyring.FileBackend}, 0},
	}
	for _, tc := range tests {
		sel, err := selectBackends("auto", tc.goos, env(nil), tc.available)
		if err != nil {
			t.Fatalf("%s: selectBackends: %v", tc.goos, err)
		}
		if !slices.Equal(sel.allowed, tc.want) || len(sel.skipped) != tc.skipped {
			t.Errorf("%s: selection = %+v, want allowed %v with %d skipped", tc.goos, sel, tc.want, tc.skipped)
		}
	}
}

func failingOpen(keyring.Config) (keyring.Keyring, error) {
	return nil, keyring.ErrNoAvailImpl
}

func fileConfig(t *testing.T) *keyring.Config {
	t.Helper()
	return &keyring.Config{FileDir: t.TempDir(), FilePasswordFunc: keyring.FixedStringPrompt("test")}
}

func TestOpenSelectedNamedBackendDoesNotFallBack(t *testing.T) {
	sel := backendSelection{
		requested: keyring.SecretServiceBackend,
		allowed:   []keyring.BackendType{keyring.SecretServiceBackend},
	}
	var warnings []string
	ring, _, err := openSelected(fileConfig(t), sel, "linux", failingOpen, func(m string) { warnings = append(warnings, m) })
	if err == nil {
		t.Fatalf("openSelected = %T, want an error", ring)
	}
	if !strings.Contains(err.Error(), "MOG_KEYRING_BACKEND=secret-service") || !errors.Is(err, keyring.ErrNoAvailImpl) {
		t.Fatalf("error = %v, want it to name the setting and wrap the backend error", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %q, want none", warnings)
	}
}

func TestOpenSelectedAutoWarnsOnFileFallback(t *testing.T) {
	sel, err := selectBackends("auto", "linux", env(nil), linuxBackends)
	if err != nil {
		t.Fatalf("selectBackends: %v", err)
	}
	cfg := fileConfig(t)
	var warnings []string
	ring, backend, err := openSelected(cfg, sel, "linux", failingOpen, func(m string) { warnings = append(warnings, m) })
	if err != nil {
		t.Fatalf("openSelected: %v", err)
	}
	if _, ok := ring.(*atomicFileKeyring); !ok || backend != keyring.FileBackend {
		t.Fatalf("opened %T (%s), want the atomic file keyring", ring, backend)
	}
	if len(warnings) != 1 {
		t.Fatalf("warnings = %q, want one", warnings)
	}
	for _, want := range []string{
		cfg.FileDir,
		"secret-service: skipped because DBUS_SESSION_BUS_ADDRESS is not set",
		"pass: could not be opened",
		"gnome-keyring",
		"MOG_KEYRING_BACKEND=file",
	} {
		if !strings.Contains(warnings[0], want) {
			t.Errorf("warning does not mention %q:\n%s", want, warnings[0])
		}
	}
}

func TestOpenSelectedNamedFileBackendDoesNotWarn(t *testing.T) {
	sel, err := selectBackends("file", "linux", env(nil), linuxBackends)
	if err != nil {
		t.Fatalf("selectBackends: %v", err)
	}
	var warnings []string
	_, backend, err := openSelected(fileConfig(t), sel, "linux", failingOpen, func(m string) { warnings = append(warnings, m) })
	if err != nil || backend != keyring.FileBackend {
		t.Fatalf("openSelected = %s, %v; want the file backend", backend, err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %q, want none", warnings)
	}
}

func TestOpenSelectedAutoUsesANativeBackendWithoutWarning(t *testing.T) {
	sel, err := selectBackends("auto", "darwin", env(nil), []keyring.BackendType{keyring.KeychainBackend, keyring.FileBackend})
	if err != nil {
		t.Fatalf("selectBackends: %v", err)
	}
	native := keyring.NewArrayKeyring(nil)
	open := func(cfg keyring.Config) (keyring.Keyring, error) {
		if !slices.Equal(cfg.AllowedBackends, []keyring.BackendType{keyring.KeychainBackend}) {
			t.Errorf("open called with %v, want only keychain", cfg.AllowedBackends)
		}
		return native, nil
	}
	var warnings []string
	ring, backend, err := openSelected(fileConfig(t), sel, "darwin", open, func(m string) { warnings = append(warnings, m) })
	if err != nil || ring != native || backend != keyring.KeychainBackend {
		t.Fatalf("openSelected = %T (%s), %v; want the native keyring", ring, backend, err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %q, want none", warnings)
	}
}

func TestOpenBackendsTimesOutAnUnresponsiveDBusBackend(t *testing.T) {
	orig := dbusOpenTimeout
	dbusOpenTimeout = 10 * time.Millisecond
	release := make(chan struct{})
	t.Cleanup(func() {
		close(release)
		dbusOpenTimeout = orig
	})
	hang := func(keyring.Config) (keyring.Keyring, error) {
		<-release
		return nil, keyring.ErrNoAvailImpl
	}

	cfg := fileConfig(t)
	cfg.AllowedBackends = []keyring.BackendType{keyring.SecretServiceBackend, keyring.FileBackend}
	_, backend, failures, err := openBackends(cfg, hang)
	if err != nil || backend != keyring.FileBackend {
		t.Fatalf("openBackends = %s, %v; want the file backend", backend, err)
	}
	if len(failures) != 1 || !strings.Contains(failures[0], "secret-service: timed out") {
		t.Fatalf("failures = %q, want a secret-service timeout", failures)
	}
}

func TestOnceWarnerWritesOnlyTheFirstMessage(t *testing.T) {
	var buf bytes.Buffer
	warn := newOnceWarner(&buf)
	warn("first\n")
	warn("second\n")
	if buf.String() != "first\n" {
		t.Fatalf("output = %q, want only the first message", buf.String())
	}
}

func TestFileKeyringRejectsAnEmptyPassphrase(t *testing.T) {
	dir := t.TempDir()
	key := TokenKey("someone@example.com")
	// Seed an item the way an older build stored it after an empty passphrase.
	upstream, err := keyring.Open(keyring.Config{
		AllowedBackends:  []keyring.BackendType{keyring.FileBackend},
		FileDir:          dir,
		FilePasswordFunc: keyring.FixedStringPrompt(""),
	})
	if err != nil {
		t.Fatalf("open upstream file keyring: %v", err)
	}
	if err := upstream.Set(keyring.Item{Key: key, Data: []byte("old")}); err != nil {
		t.Fatalf("upstream Set: %v", err)
	}

	ring, err := openKeyring(&keyring.Config{
		AllowedBackends:  []keyring.BackendType{keyring.FileBackend},
		FileDir:          dir,
		FilePasswordFunc: keyring.FixedStringPrompt(""),
	})
	if err != nil {
		t.Fatalf("openKeyring: %v", err)
	}
	if _, err := ring.Get(key); !errors.Is(err, errEmptyPassphrase) {
		t.Fatalf("Get error = %v, want errEmptyPassphrase", err)
	}
	if err := ring.Set(keyring.Item{Key: key, Data: []byte("secret")}); !errors.Is(err, errEmptyPassphrase) {
		t.Fatalf("Set error = %v, want errEmptyPassphrase", err)
	}
}

func TestKeyringStoreRejectsAnEmptyPromptedPassphrase(t *testing.T) {
	t.Setenv("MOG_CONFIG_DIR", t.TempDir())
	t.Setenv(keyringBackendEnv, "file")
	t.Setenv("MOG_KEYRING_PASSWORD", "")

	tty, err := os.CreateTemp(t.TempDir(), "tty")
	if err != nil {
		t.Fatalf("CreateTemp: %v", err)
	}
	origOpen, origRead := openPromptTTY, readPassword
	t.Cleanup(func() { openPromptTTY, readPassword = origOpen, origRead })
	openPromptTTY = func() (*os.File, error) { return tty, nil }
	readPassword = func(int) ([]byte, error) { return nil, nil }

	store, err := NewKeyringStore()
	if err != nil {
		t.Fatalf("NewKeyringStore: %v", err)
	}
	if err := store.Set(TokenKey("someone@example.com"), "secret"); !errors.Is(err, errEmptyPassphrase) {
		t.Fatalf("Set error = %v, want errEmptyPassphrase", err)
	}
}

func TestKeyringStoreUsesTheRequestedFileBackend(t *testing.T) {
	t.Setenv("MOG_CONFIG_DIR", t.TempDir())
	t.Setenv(keyringBackendEnv, "file")
	t.Setenv("MOG_KEYRING_PASSWORD", "secret")

	store, err := NewKeyringStore()
	if err != nil {
		t.Fatalf("NewKeyringStore: %v", err)
	}
	if store.Backend() != "file" {
		t.Fatalf("Backend() = %q, want file", store.Backend())
	}
	if err := store.Set(TokenKey("someone@example.com"), "token"); err != nil {
		t.Fatalf("Set: %v", err)
	}
}

func TestKeyringStoreRejectsAnUnknownBackend(t *testing.T) {
	t.Setenv("MOG_CONFIG_DIR", t.TempDir())
	t.Setenv(keyringBackendEnv, "keyctl")

	if _, err := NewKeyringStore(); err == nil || !strings.Contains(err.Error(), "unknown MOG_KEYRING_BACKEND") {
		t.Fatalf("NewKeyringStore error = %v, want an unknown-backend error", err)
	}
}
