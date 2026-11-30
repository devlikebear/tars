package focuspipeline

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// A missing file means "none": no pipeline, no bots. Not being able to tell
// must never mean that, because sessions are deleted and files are written
// over on the answer, and a "not exist" error alone does not settle it:
//
//   - on Windows syscall.ENOTDIR is ERROR_PATH_NOT_FOUND, which counts as not
//     exist: reading a file as a folder, or a path below a file, gives it. So
//     does a network share that cannot be reached (ERROR_BAD_NETPATH);
//   - on every system a broken link gives it, such as one to a disk that is
//     not mounted.

// errCannotTell replaces such an error. It must not count as not exist.
var errCannotTell = errors.New("cannot tell whether the file exists: a folder or link on its path cannot be read")

// confirmFileMissing is nil when err, from opening the file at path, means
// that there is none, and the error to report otherwise.
func confirmFileMissing(path string, err error) error {
	if !os.IsNotExist(err) {
		return err
	}
	// Only a link is checked for: a file here was written since err, which
	// was true when it was returned.
	if info, lerr := os.Lstat(path); lerr == nil && info.Mode()&fs.ModeSymlink != 0 {
		return errCannotTell
	}
	return confirmFolderMissing(filepath.Dir(path), err)
}

// confirmFolderMissing is the same for an error from reading the folder dir.
func confirmFolderMissing(dir string, err error) error {
	if !os.IsNotExist(err) {
		return err
	}
	if !folderMayLackIt(dir, os.Lstat, os.Stat) {
		return errCannotTell
	}
	return nil
}

// folderMayLackIt reports whether the nearest thing that exists on dir's
// path, dir included, is a folder that can be looked at. Only then does "not
// exist" mean missing. lstat and stat are parameters so that tests can
// answer as Windows does.
func folderMayLackIt(dir string, lstat, stat func(string) (fs.FileInfo, error)) bool {
	for dir = filepath.Clean(dir); ; {
		_, err := lstat(dir)
		if err == nil {
			info, err := stat(dir)
			return err == nil && info.IsDir()
		}
		parent := filepath.Dir(dir)
		if !os.IsNotExist(err) || parent == dir {
			return false
		}
		dir = parent
	}
}
