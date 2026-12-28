package secrets

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/99designs/keyring"
)

// keyringBackendEnv selects the credential store. Apart from "auto", its
// values are the names of 99designs/keyring backend types.
const keyringBackendEnv = "MOG_KEYRING_BACKEND"

const backendAuto = "auto"

// backendChoice is a backend MOG_KEYRING_BACKEND can name and the platforms
// on which the keyring library provides it.
type backendChoice struct {
	backend   keyring.BackendType
	platforms string
	supports  func(goos string) bool
}

// backendChoices leaves out keyctl: it keeps tokens in kernel memory, which
// is lost on reboot, and with mog's configuration it has never opened.
var backendChoices = []backendChoice{
	{keyring.KeychainBackend, "macOS", onlyOn(goosDarwin)},
	{keyring.SecretServiceBackend, "Linux", onlyOn(goosLinux)},
	{keyring.KWalletBackend, "Linux", onlyOn(goosLinux)},
	{keyring.WinCredBackend, "Windows", onlyOn(goosWindows)},
	{keyring.PassBackend, "macOS, Linux and BSD", func(goos string) bool { return goos != goosWindows }},
	{keyring.FileBackend, "every platform", func(string) bool { return true }},
}

const (
	goosDarwin  = "darwin"
	goosLinux   = "linux"
	goosWindows = "windows"
)

func onlyOn(want string) func(string) bool {
	return func(goos string) bool { return goos == want }
}

func backendNames() []string {
	names := make([]string, 0, 1+len(backendChoices))
	names = append(names, backendAuto)
	for _, c := range backendChoices {
		names = append(names, string(c.backend))
	}
	return names
}

// parseBackend reads a MOG_KEYRING_BACKEND value. It returns
// keyring.InvalidBackend for auto mode, which an empty value also selects.
func parseBackend(value, goos string) (keyring.BackendType, error) {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" || v == backendAuto {
		return keyring.InvalidBackend, nil
	}
	for _, c := range backendChoices {
		if string(c.backend) != v {
			continue
		}
		if !c.supports(goos) {
			return "", fmt.Errorf("%s=%s is not supported on %s; that backend is only available on %s",
				keyringBackendEnv, v, osName(goos), c.platforms)
		}
		return c.backend, nil
	}
	return "", fmt.Errorf("unknown %s value %q; use one of: %s",
		keyringBackendEnv, value, strings.Join(backendNames(), ", "))
}

func osName(goos string) string {
	switch goos {
	case goosDarwin:
		return "macOS"
	case goosLinux:
		return "Linux"
	case goosWindows:
		return "Windows"
	}
	return goos
}

// autoCandidates lists the native backends auto mode tries, in order, before
// the file backend. On macOS only the Keychain is tried, so an installed pass
// does not take over from it.
func autoCandidates(goos string) []keyring.BackendType {
	switch goos {
	case goosDarwin:
		return []keyring.BackendType{keyring.KeychainBackend}
	case goosLinux:
		return []keyring.BackendType{keyring.SecretServiceBackend, keyring.KWalletBackend, keyring.PassBackend}
	case goosWindows:
		return []keyring.BackendType{keyring.WinCredBackend}
	}
	return []keyring.BackendType{keyring.PassBackend}
}

func usesDBus(b keyring.BackendType) bool {
	return b == keyring.SecretServiceBackend || b == keyring.KWalletBackend
}

// dbusSessionProblem explains why a DBUS_SESSION_BUS_ADDRESS value gives no
// usable session bus, or returns "" when it looks usable.
func dbusSessionProblem(addr string) string {
	addr = strings.TrimSpace(addr)
	switch {
	case addr == "":
		return "DBUS_SESSION_BUS_ADDRESS is not set"
	case strings.HasPrefix(addr, "disabled:"):
		return "DBUS_SESSION_BUS_ADDRESS is disabled:"
	}
	return ""
}

// unavailableReason explains why the keyring library did not register b.
func unavailableReason(b keyring.BackendType) string {
	switch {
	case b == keyring.KeychainBackend:
		return "this build has no Keychain support (it was built without cgo)"
	case usesDBus(b):
		return "no D-Bus session bus was reachable when mog started"
	}
	return "not available on this system"
}

// backendSelection is the set of backends openSelected tries.
type backendSelection struct {
	// requested is the backend MOG_KEYRING_BACKEND names, or
	// keyring.InvalidBackend in auto mode.
	requested keyring.BackendType
	allowed   []keyring.BackendType
	// skipped explains each native backend auto mode left out of allowed.
	skipped []string
}

// selectBackends resolves a MOG_KEYRING_BACKEND value against the backends
// the keyring library registered for this process. A named backend is the
// only one allowed. Auto mode allows the platform's native backends and then
// the file backend, leaving out the D-Bus backends on Linux without a session
// bus, where opening them can hang.
func selectBackends(value, goos string, getenv func(string) string, available []keyring.BackendType) (backendSelection, error) {
	requested, err := parseBackend(value, goos)
	if err != nil {
		return backendSelection{}, err
	}
	if requested != keyring.InvalidBackend {
		if !slices.Contains(available, requested) {
			return backendSelection{}, fmt.Errorf("%s=%s: %s", keyringBackendEnv, requested, unavailableReason(requested))
		}
		return backendSelection{requested: requested, allowed: []keyring.BackendType{requested}}, nil
	}

	var sel backendSelection
	for _, b := range autoCandidates(goos) {
		switch {
		case !slices.Contains(available, b):
			sel.skipped = append(sel.skipped, fmt.Sprintf("%s: %s", b, unavailableReason(b)))
		case goos == goosLinux && usesDBus(b) && dbusSessionProblem(getenv("DBUS_SESSION_BUS_ADDRESS")) != "":
			sel.skipped = append(sel.skipped, fmt.Sprintf("%s: skipped because %s",
				b, dbusSessionProblem(getenv("DBUS_SESSION_BUS_ADDRESS"))))
		default:
			sel.allowed = append(sel.allowed, b)
		}
	}
	sel.allowed = append(sel.allowed, keyring.FileBackend)
	return sel, nil
}

// openFunc opens a keyring; keyring.Open outside tests.
type openFunc func(keyring.Config) (keyring.Keyring, error)

// dbusOpenTimeout bounds opening a D-Bus backend, which can block
// indefinitely when the service is installed but unresponsive.
var dbusOpenTimeout = 10 * time.Second

// openWithTimeout gives up on open after timeout. The goroutine running it
// may stay blocked until the process exits.
func openWithTimeout(cfg *keyring.Config, open openFunc, timeout time.Duration) (keyring.Keyring, error) {
	type result struct {
		ring keyring.Keyring
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		ring, err := open(*cfg)
		ch <- result{ring, err}
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case res := <-ch:
		return res.ring, res.err
	case <-timer.C:
		return nil, fmt.Errorf("timed out after %s waiting for the D-Bus service to respond", timeout)
	}
}

// openErrorText describes a failed open. keyring.Open reports every failure
// as ErrNoAvailImpl, whose text claims the backend does not exist.
func openErrorText(err error) string {
	if errors.Is(err, keyring.ErrNoAvailImpl) {
		return "could not be opened"
	}
	return err.Error()
}

// openSelected opens the first backend in sel that works. When auto mode ends
// up on the file backend, warn receives a message naming why each native
// backend was not used. A backend named by MOG_KEYRING_BACKEND never falls
// back.
func openSelected(cfg *keyring.Config, sel backendSelection, goos string, open openFunc, warn func(string)) (keyring.Keyring, keyring.BackendType, error) {
	sub := *cfg
	sub.AllowedBackends = sel.allowed
	ring, backend, failures, err := openBackends(&sub, open)
	if err != nil {
		if sel.requested != keyring.InvalidBackend {
			return nil, "", fmt.Errorf("%s=%s: %w", keyringBackendEnv, sel.requested, err)
		}
		return nil, "", err
	}
	if sel.requested == keyring.InvalidBackend && backend == keyring.FileBackend {
		reasons := append(slices.Clone(sel.skipped), failures...)
		warn(fallbackWarning(goos, cfg.FileDir, reasons))
	}
	return ring, backend, nil
}

func fallbackWarning(goos, fileDir string, reasons []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "warning: no native credential store could be used, so tokens are kept in the encrypted file keyring in %s\n", fileDir)
	for _, r := range reasons {
		fmt.Fprintf(&b, "  %s\n", r)
	}
	switch goos {
	case goosLinux:
		b.WriteString("To use the Secret Service, install and start a provider such as gnome-keyring or KeePassXC in a D-Bus session; " +
			"set MOG_KEYRING_BACKEND=secret-service to fail instead of falling back.\n")
	case goosDarwin:
		b.WriteString("To use the macOS Keychain, run a build compiled with cgo, such as a release build.\n")
	case goosWindows:
		b.WriteString("To use the Windows Credential Manager, check that it is available to this user; " +
			"set MOG_KEYRING_BACKEND=wincred to fail instead of falling back.\n")
	default:
		b.WriteString("To use pass, install it and initialise a password store; " +
			"set MOG_KEYRING_BACKEND=pass to fail instead of falling back.\n")
	}
	b.WriteString("To keep the file keyring and silence this warning, set MOG_KEYRING_BACKEND=file.\n")
	return b.String()
}

// newOnceWarner returns a function that writes only its first message to w,
// so a process that opens the store more than once warns a single time.
func newOnceWarner(w io.Writer) func(string) {
	var once sync.Once
	return func(msg string) {
		once.Do(func() { fmt.Fprint(w, msg) })
	}
}
