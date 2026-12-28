package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// uploadScope confines the local files an MCP tool call may read and send to
// Graph: mail attachments, inline images and event attachments. The CLI has
// none, so its paths are the operator's own choice; an MCP call's paths are
// the agent's, and the agent reads untrusted mail, so a path it chooses could
// otherwise mail an SSH key or a token cache to anyone. They must stay under
// the directory the operator named with `mog mcp --upload-dir`.
//
// Every file is opened through an os.Root held for the server's lifetime, so
// neither a symlink inside the directory nor one swapped in later can lead
// outside it. It lives on RunContext, not RootFlags, so no tool argument or
// MOG_* variable can reach it.
type uploadScope struct {
	path    string   // resolved --upload-dir; empty refuses every read
	root    *os.Root // open while path is set
	refusal string   // why reading is off, when path is empty
}

// errUploadsOff is returned for any local read through MCP that the operator
// has not enabled.
var errUploadsOff = errors.New("reading local files is off for MCP tools")

// newUploadScope opens the operator's --upload-dir. Without a directory, every
// read is refused. The directory must already exist: an empty one created here
// would have nothing to send.
func newUploadScope(dir string) (*uploadScope, error) {
	if dir == "" {
		return &uploadScope{refusal: "start `mog mcp` with --upload-dir to allow it"}, nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolving --upload-dir: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("resolving --upload-dir: %w", err)
	}
	root, err := os.OpenRoot(resolved)
	if err != nil {
		return nil, fmt.Errorf("opening --upload-dir: %w", err)
	}
	return &uploadScope{path: resolved, root: root}, nil
}

// enabled reports whether this scope permits any read.
func (s *uploadScope) enabled() bool { return s.path != "" }

// rel returns p as a path relative to the root, refusing anything that
// lexically leaves it. A relative p is taken under the root. Symlinks are left
// to os.Root, which refuses any that lead outside when the file is opened.
func (s *uploadScope) rel(p string) (string, error) {
	if !s.enabled() {
		return "", fmt.Errorf("%w: %s", errUploadsOff, s.refusal)
	}
	rel, ok := relWithin(s.path, p)
	if !ok {
		return "", fmt.Errorf("%s is outside --upload-dir %s", p, s.path)
	}
	return rel, nil
}

// read reads a regular file of at most limit bytes from under the root, with
// the checks readLocalFile makes.
func (s *uploadScope) read(p string, limit int64) ([]byte, error) {
	rel, err := s.rel(p)
	if err != nil {
		return nil, err
	}
	return readCheckedFile(p, limit,
		func(string) (os.FileInfo, error) { return s.root.Stat(rel) },
		func(string) (*os.File, error) { return s.root.OpenFile(rel, openReadNoBlock, 0) })
}

// readLocal reads a local file a command sends to Graph: as given for the CLI,
// confined to --upload-dir for an MCP call.
func (r *RunContext) readLocal(path string, limit int64) ([]byte, error) {
	if r.uploads != nil {
		return r.uploads.read(path, limit)
	}
	return readLocalFile(path, limit)
}
