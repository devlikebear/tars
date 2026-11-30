package focuspipeline

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// mustNotLookMissing checks every read that answers "none" for a missing
// file, with a sessions and templates folder that cannot be read.
func mustNotLookMissing(t *testing.T, dir string) {
	t.Helper()
	s := NewStore(dir)
	if _, err := s.Unreadable(); err == nil || os.IsNotExist(err) {
		t.Errorf("Unreadable: %v", err)
	}
	if exists, err := s.Exists("s1"); exists || err == nil || os.IsNotExist(err) {
		t.Errorf("Exists: %v %v", exists, err)
	}
	if _, ok, err := s.Get("s1"); ok || err == nil || os.IsNotExist(err) {
		t.Errorf("Get: %v %v", ok, err)
	}
	if _, exists, err := startsAsBotFile(filepath.Join(dir, "s1"+fileSuffix)); exists || err == nil || os.IsNotExist(err) {
		t.Errorf("startsAsBotFile: %v %v", exists, err)
	}
	if !TemplateFileMayNameBots(dir, "team.yaml") {
		t.Error("TemplateFileMayNameBots ruled out a file it could not look for")
	}
}

func TestMissing_AFolderThatCannotBeReadIsNotNone(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// On Windows these reads fail with an error that counts as not exist.
	t.Run("a file", func(t *testing.T) { mustNotLookMissing(t, file) })
	t.Run("below a file", func(t *testing.T) { mustNotLookMissing(t, filepath.Join(file, "a", "b")) })

	// A broken link to a folder fails that way on every system.
	link := filepath.Join(root, "link")
	if err := os.Symlink(filepath.Join(root, "gone"), link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if _, err := os.ReadDir(link); !os.IsNotExist(err) {
		t.Fatalf("a broken link reads as %v", err)
	}
	t.Run("a broken link", func(t *testing.T) { mustNotLookMissing(t, link) })
	t.Run("below a broken link", func(t *testing.T) { mustNotLookMissing(t, filepath.Join(link, "a", "b")) })
}

func TestMissing_ABrokenLinkToAFileIsNotNone(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"s1" + fileSuffix, "team.yaml"} {
		if err := os.Symlink(filepath.Join(dir, "gone"), filepath.Join(dir, name)); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
	}
	s := NewStore(dir)
	if exists, err := s.Exists("s1"); err != nil || !exists {
		t.Errorf("Exists: %v %v", exists, err)
	}
	if _, ok, err := s.Get("s1"); ok || err == nil {
		t.Errorf("Get: %v %v", ok, err)
	}
	if ids, err := s.Unreadable(); err != nil || strings.Join(ids, " ") != "s1" {
		t.Errorf("Unreadable: %v %v", ids, err)
	}
	if err := s.Save(New("s1", "g", time.Now())); err == nil {
		t.Error("Save replaced the link")
	}
	if !TemplateFileMayNameBots(dir, "team.yaml") {
		t.Error("TemplateFileMayNameBots ruled out a file it could not read")
	}
}

func TestMissing_AMissingFileOrFolderIsStillNone(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{root, filepath.Join(root, "a"), filepath.Join(root, "a", "b", "c")} {
		s := NewStore(dir)
		if ids, err := s.Unreadable(); err != nil || ids != nil {
			t.Errorf("Unreadable: %v %v", ids, err)
		}
		if exists, err := s.Exists("s1"); err != nil || exists {
			t.Errorf("Exists: %v %v", exists, err)
		}
		if _, ok, err := s.Get("s1"); err != nil || ok {
			t.Errorf("Get: %v %v", ok, err)
		}
		if TemplateFileMayNameBots(dir, "team.yaml") {
			t.Error("TemplateFileMayNameBots: a missing file names bots")
		}
	}
	if err := NewStore(filepath.Join(root, "new", "sessions")).Save(New("s1", "g", time.Now())); err != nil {
		t.Errorf("Save into a new folder: %v", err)
	}
	// A folder named by a relative path.
	t.Chdir(root)
	if exists, err := NewStore(filepath.Join("x", "sessions")).Exists("s1"); err != nil || exists {
		t.Errorf("relative: %v %v", exists, err)
	}
}

// windowsFS answers as Windows does: a path below a file is "not exist".
type windowsFS struct{}

func (windowsFS) asWindows(info fs.FileInfo, err error) (fs.FileInfo, error) {
	if errors.Is(err, syscall.ENOTDIR) {
		return nil, fs.ErrNotExist
	}
	return info, err
}
func (w windowsFS) lstat(p string) (fs.FileInfo, error) { return w.asWindows(os.Lstat(p)) }
func (w windowsFS) stat(p string) (fs.FileInfo, error)  { return w.asWindows(os.Stat(p)) }

func TestFolderMayLackIt_WithWindowsErrors(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var w windowsFS
	for dir, want := range map[string]bool{
		root:                               true,
		filepath.Join(root, "a", "b"):      true,
		file:                               false,
		filepath.Join(file, "a"):           false,
		filepath.Join(file, "a", "b", "c"): false,
	} {
		if got := folderMayLackIt(dir, w.lstat, w.stat); got != want {
			t.Errorf("%s: %v", strings.TrimPrefix(dir, root), got)
		}
	}
	// An unreachable network share: nothing exists, up to its root.
	none := func(string) (fs.FileInfo, error) { return nil, fs.ErrNotExist }
	if folderMayLackIt(filepath.Join(root, "a"), none, none) {
		t.Error("nothing on the path exists, and the file is called missing")
	}
	denied := func(string) (fs.FileInfo, error) { return nil, fs.ErrPermission }
	if folderMayLackIt(root, denied, denied) {
		t.Error("the folder cannot be looked at, and the file is called missing")
	}
}

func TestConfirmMissing_WithWindowsErrors(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// What Windows reports for ReadDir of a file and for a file below one.
	if err := confirmFolderMissing(file, fs.ErrNotExist); err == nil || os.IsNotExist(err) {
		t.Errorf("folder: %v", err)
	}
	if err := confirmFileMissing(filepath.Join(file, "x"), fs.ErrNotExist); err == nil || os.IsNotExist(err) {
		t.Errorf("file: %v", err)
	}
	if err := confirmFileMissing(filepath.Join(root, "x"), fs.ErrNotExist); err != nil {
		t.Errorf("missing file: %v", err)
	}
	if err := confirmFolderMissing(filepath.Join(root, "x"), fs.ErrNotExist); err != nil {
		t.Errorf("missing folder: %v", err)
	}
	if err := confirmFileMissing(filepath.Join(root, "x"), fs.ErrPermission); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("another error: %v", err)
	}
}
