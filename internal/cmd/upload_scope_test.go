package cmd

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newTestUploads returns a scope rooted in a fresh directory holding
// photo.png, sub/photo.png and a link to each of them.
func newTestUploads(t *testing.T) *uploadScope {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "uploads")
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"photo.png", filepath.Join("sub", "photo.png")} {
		if err := os.WriteFile(filepath.Join(dir, name), testPNG, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("photo.png", filepath.Join(dir, "link.png")); err != nil {
		t.Fatal(err)
	}
	return mustUploads(t, dir)
}

func mustUploads(t *testing.T, dir string) *uploadScope {
	t.Helper()
	s, err := newUploadScope(dir)
	if err != nil {
		t.Fatalf("newUploadScope: %v", err)
	}
	if s.root != nil {
		t.Cleanup(func() { _ = s.root.Close() })
	}
	return s
}

// secretFile writes a file outside any scope, standing in for an SSH key or
// a token cache.
func secretFile(t *testing.T) string {
	t.Helper()
	return writeTestFile(t, "id_ed25519", testPNG)
}

func TestUploadScope_OffUnlessADirectoryIsNamed(t *testing.T) {
	secret := secretFile(t)
	for name, scope := range map[string]*uploadScope{
		"no dir": mustUploads(t, ""),
		"zero":   {},
	} {
		if scope.enabled() {
			t.Errorf("%s: scope enabled", name)
		}
		for _, p := range []string{secret, "photo.png"} {
			if _, err := scope.read(p, 1<<20); !errors.Is(err, errUploadsOff) {
				t.Errorf("%s: read(%q) err = %v, want errUploadsOff", name, p, err)
			}
		}
	}
}

func TestUploadScope_MissingDirectoryFailsAtLaunch(t *testing.T) {
	if _, err := newUploadScope(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Error("a missing --upload-dir was accepted")
	}
}

func TestUploadScope_ReadsUnderTheRoot(t *testing.T) {
	s := newTestUploads(t)
	for _, p := range []string{
		"photo.png",
		"sub/photo.png",
		"sub/../photo.png",
		"link.png",
		filepath.Join(s.path, "sub", "photo.png"),
	} {
		data, err := s.read(p, 1<<20)
		if err != nil || string(data) != string(testPNG) {
			t.Errorf("read(%q) = %q, %v", p, data, err)
		}
	}
	if _, err := s.read("photo.png", int64(len(testPNG)-1)); err == nil {
		t.Error("a file over the limit was read")
	}
	if _, err := s.read("sub", 1<<20); err == nil {
		t.Error("a directory was read")
	}
}

// The paths an injected prompt would aim for: keys and token caches, by
// absolute path or traversal.
func TestUploadScope_RefusesPathsOutsideTheRoot(t *testing.T) {
	s := newTestUploads(t)
	secret := secretFile(t)
	rel, err := filepath.Rel(s.path, secret)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		secret,
		rel,
		"../id_ed25519",
		"sub/../../id_ed25519",
		filepath.Dir(s.path),
		"/etc/passwd",
	} {
		if data, err := s.read(p, 1<<20); err == nil {
			t.Errorf("read(%q) accepted: %q", p, data)
		}
	}
}

func TestUploadScope_RefusesSymlinksThatLeaveTheRoot(t *testing.T) {
	s := newTestUploads(t)
	secret := secretFile(t)
	if err := os.Symlink(secret, filepath.Join(s.path, "key.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(secret), filepath.Join(s.path, "escape")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"key.png", "escape/id_ed25519", filepath.Join(s.path, "key.png")} {
		if data, err := s.read(p, 1<<20); err == nil {
			t.Errorf("read(%q) through a symlink out of the root accepted: %q", p, data)
		}
	}
}

func TestUploadScope_RootMayItselfBeASymlink(t *testing.T) {
	target := newTestUploads(t).path
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := mustUploads(t, link).read("photo.png", 1<<20); err != nil {
		t.Errorf("read under a symlinked root: %v", err)
	}
}

func TestRunContext_CLIReadsAreUnconfined(t *testing.T) {
	secret := secretFile(t)
	if data, err := (&RunContext{}).readLocal(secret, 1<<20); err != nil || string(data) != string(testPNG) {
		t.Errorf("readLocal = %q, %v", data, err)
	}
}

// uploadCases are the curated tools that read a local file, each with the
// argument that names it.
var uploadCases = []struct {
	tool string
	path []string
	args func(p string) map[string]any
	read func(field func(string) any) string
}{
	{"mail_send", []string{"mail", "send"},
		func(p string) map[string]any {
			return map[string]any{"to": []any{"a@example.com"}, "subject": "s", "body": "b", "attach": []any{p}}
		},
		func(field func(string) any) string { return field("Attach").([]string)[0] }},
	{"mail_reply", []string{"mail", "reply"},
		func(p string) map[string]any {
			return map[string]any{"id": "M", "body": `<img src="cid:logo">`, "html": true, "draft": true, "inline": []any{"logo=" + p}}
		},
		func(field func(string) any) string {
			return strings.TrimPrefix(field("Inline").([]string)[0], "logo=")
		}},
	{"mail_drafts_create", []string{"mail", "drafts", "create"},
		func(p string) map[string]any {
			return map[string]any{"to": []any{"a@example.com"}, "subject": "s", "body": `<img src="cid:logo">`, "html": true, "inline": []any{"logo=" + p}}
		},
		func(field func(string) any) string {
			return strings.TrimPrefix(field("Inline").([]string)[0], "logo=")
		}},
	{"calendar_attachments_add", []string{"calendar", "attachments", "add"},
		func(p string) map[string]any { return map[string]any{"event-id": "E", "file": p} },
		func(field func(string) any) string { return field("File").(string) }},
}

// Without --upload-dir no tool call may name a local file at all, and the
// refusal comes before kong could stat the path.
func TestMCPUploadPaths_RefusedByDefault(t *testing.T) {
	secret := secretFile(t)
	for _, tc := range uploadCases {
		for name, env := range map[string]*callEnv{
			"no scope": {},
			"off":      {uploads: mustUploads(t, "")},
		} {
			b := bindingFor(t, tc.tool, env, tc.path...)
			for _, p := range []string{secret, "photo.png"} {
				if argv, err := buildArgv(b, tc.args(p)); !errors.Is(err, errUploadsOff) {
					t.Errorf("%s %s: buildArgv(%q) = %v, %v; want errUploadsOff", tc.tool, name, p, argv, err)
				}
			}
		}
	}
}

// With --upload-dir a relative path lands under it once kong has parsed it,
// and anything leaving it is refused before parsing.
func TestMCPUploadPaths_ConfinedToTheUploadDir(t *testing.T) {
	s := newTestUploads(t)
	env := &callEnv{uploads: s}
	secret := secretFile(t)
	for _, tc := range uploadCases {
		t.Run(tc.tool, func(t *testing.T) {
			b := bindingFor(t, tc.tool, env, tc.path...)
			for p, want := range map[string]string{
				"photo.png":                            filepath.Join(s.path, "photo.png"),
				"sub/photo.png":                        filepath.Join(s.path, "sub", "photo.png"),
				filepath.Join(s.path, "sub/photo.png"): filepath.Join(s.path, "sub", "photo.png"),
				"~/photo.png":                          filepath.Join(s.path, "~", "photo.png"),
			} {
				argv, err := buildArgv(b, tc.args(p))
				if err != nil {
					t.Errorf("buildArgv(%q): %v", p, err)
					continue
				}
				// calendar attachments add checks the file exists while parsing.
				if strings.HasPrefix(p, "~") && tc.tool == "calendar_attachments_add" {
					continue
				}
				_, kctx, err := prepareCall(argv, env)
				if err != nil {
					t.Errorf("prepareCall(%q): %v", p, err)
					continue
				}
				field := func(name string) any { return kctx.Selected().Target.FieldByName(name).Interface() }
				if got := tc.read(field); got != want {
					t.Errorf("%q parsed as %q, want %q", p, got, want)
				}
			}
			for _, p := range []string{secret, "../id_ed25519", "sub/../../x", "/etc/passwd"} {
				if argv, err := buildArgv(b, tc.args(p)); err == nil {
					t.Errorf("buildArgv(%q) accepted: %v", p, argv)
				}
			}
		})
	}
}

// runUploading runs a command as an MCP call would, with reads confined to s,
// and reports how many Graph requests it made.
func runUploading(t *testing.T, s *uploadScope, argv ...string) (int, error) {
	t.Helper()
	calls := 0
	client := testMailListClient(t, func(req *http.Request) *http.Response { //nolint:bodyclose // a fake transport; the client closes what it returns
		calls++
		return graphJSONResponse(req, `{"@odata.type":"#microsoft.graph.fileAttachment","id":"att-1","name":"photo.png"}`)
	})
	cli := &CLI{}
	parser, err := newKongParser(cli)
	if err != nil {
		t.Fatal(err)
	}
	kctx, err := parser.Parse(argv)
	if err != nil {
		t.Fatalf("parse %v: %v", argv, err)
	}
	_, _, err = captureStd(func() error {
		return kctx.Run(&RunContext{Ctx: context.Background(), Flags: &cli.RootFlags, client: client, uploads: s, stdinIsProtocol: true})
	})
	return calls, err
}

// Each command an MCP tool reaches must read through the scope: inside it the
// file is read, outside it, or with reads off, nothing reaches Graph.
func TestUploadingCommandsReadOnlyThroughTheScope(t *testing.T) {
	commands := map[string]func(p string) []string{
		"mail send --attach": func(p string) []string {
			return []string{"mail", "send", "--to", "a@example.com", "--subject", "s", "--body", "b", "--attach", p}
		},
		"mail drafts create --inline": func(p string) []string {
			return []string{"mail", "drafts", "create", "--to", "a@example.com", "--subject", "s",
				"--body", `<img src="cid:logo">`, "--html", "--inline", "logo=" + p}
		},
		"mail reply --draft --inline": func(p string) []string {
			return []string{"mail", "reply", "msg-1", "--body", `<img src="cid:logo">`, "--html", "--draft", "--inline", "logo=" + p}
		},
		"calendar attachments add": func(p string) []string {
			return []string{"calendar", "attachments", "add", "event-1", p}
		},
		"send --attach": func(p string) []string {
			return []string{"send", "--to", "a@example.com", "--subject", "s", "--body", "b", "--attach", p}
		},
	}
	for name, argv := range commands {
		t.Run(name, func(t *testing.T) {
			s := newTestUploads(t)
			if _, err := runUploading(t, s, append(argv(filepath.Join(s.path, "photo.png")), "--dry-run")...); err != nil {
				t.Errorf("inside the root: %v", err)
			}

			secret := secretFile(t)
			link := filepath.Join(s.path, "key.png")
			if err := os.Symlink(secret, link); err != nil {
				t.Fatal(err)
			}
			for _, p := range []string{secret, link} {
				calls, err := runUploading(t, s, argv(p)...)
				if err == nil || calls != 0 {
					t.Errorf("read of %s: err = %v, Graph calls = %d; want a refusal before Graph", p, err, calls)
				}
			}

			calls, err := runUploading(t, mustUploads(t, ""), argv(filepath.Join(s.path, "photo.png"))...)
			if !errors.Is(err, errUploadsOff) || calls != 0 {
				t.Errorf("reads off: err = %v, Graph calls = %d; want errUploadsOff", err, calls)
			}
		})
	}
}

// A confined read sends the file it names, not a refusal or an empty body.
func TestMailSendUploadsTheConfinedFile(t *testing.T) {
	s := newTestUploads(t)
	var sent string
	client := testMailListClient(t, func(req *http.Request) *http.Response { //nolint:bodyclose // a fake transport; the client closes what it returns
		body, _ := io.ReadAll(req.Body)
		if gz, err := gzip.NewReader(bytes.NewReader(body)); err == nil {
			body, _ = io.ReadAll(gz)
		}
		sent = string(body)
		return graphJSONResponse(req, `{}`)
	})
	cli := &CLI{}
	parser, err := newKongParser(cli)
	if err != nil {
		t.Fatal(err)
	}
	kctx, err := parser.Parse([]string{"mail", "send", "--to", "a@example.com", "--subject", "s", "--body", "b",
		"--attach", filepath.Join(s.path, "sub", "photo.png")})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := captureStd(func() error {
		return kctx.Run(&RunContext{Ctx: context.Background(), Flags: &cli.RootFlags, client: client, uploads: s})
	}); err != nil {
		t.Fatalf("mail send: %v", err)
	}
	if !strings.Contains(sent, `"photo.png"`) {
		t.Errorf("sendMail request %q does not carry the attachment", sent)
	}
}

func TestUploadOnlyToolsNeedAnUploadDir(t *testing.T) {
	allow := setOf("calendar_attachments_add", "mail_drafts_create")
	for name, tc := range map[string]struct {
		uploads *uploadScope
		want    bool
	}{
		"no scope":   {nil, false},
		"off":        {mustUploads(t, ""), false},
		"upload dir": {newTestUploads(t), true},
	} {
		bindings := bindingsMap(t, &mcpConfig{allowWrite: allow, env: callEnv{uploads: tc.uploads}})
		if _, ok := bindings["calendar_attachments_add"]; ok != tc.want {
			t.Errorf("%s: calendar_attachments_add exposed = %v, want %v", name, ok, tc.want)
		}
		// Drafts without inline images are unaffected.
		if _, ok := bindings["mail_drafts_create"]; !ok {
			t.Errorf("%s: mail_drafts_create withheld", name)
		}
	}
}

// Every argument of a curated tool that names a local file must be confined.
// Kong's own file types mark most of them; inline images are CID=PATH strings,
// so the flag name marks those. A filecontent argument is read by kong while
// parsing, before any scope applies, so no curated tool may have one.
func TestUploadArgs_CoverEveryLocalPath(t *testing.T) {
	t.Parallel()
	k, err := newKongParser(&CLI{})
	if err != nil {
		t.Fatal(err)
	}
	leaves := indexLeaves(k.Model.Node)
	curated := map[string]bool{}
	for _, ct := range curatedTools {
		curated[ct.name] = true
		node := leaves[strings.Join(ct.path, ".")]
		listed := setOf(uploadArgs[ct.name]...)
		values := map[string]string{}
		for _, f := range node.Flags {
			values[f.Name] = f.Tag.Type
		}
		for _, p := range node.Positional {
			values[p.Name] = p.Tag.Type
		}
		for arg, typ := range values {
			switch {
			case typ == "filecontent":
				t.Errorf("%s: --%s is read by kong while parsing; it cannot be confined", ct.name, arg)
			case arg == outFlagName:
				// Writes, confined by saveScope.
			case typ == "path" || typ == "existingfile" || typ == "existingdir" || arg == inlineFlagName:
				if !listed[arg] {
					t.Errorf("%s: %q names a local file but is not in uploadArgs; read it through RunContext.readLocal and list it", ct.name, arg)
				}
			}
		}
		for arg := range listed {
			if _, ok := values[arg]; !ok {
				t.Errorf("uploadArgs lists %s %q, which the command does not have", ct.name, arg)
			}
		}
	}
	for name := range uploadArgs {
		if !curated[name] {
			t.Errorf("uploadArgs lists %q, which is not a curated tool", name)
		}
	}
}
