package devmemory

import (
	"errors"
	"fmt"
	"io/fs"
	"testing"
)

func TestLockHeld(t *testing.T) {
	exist := fmt.Errorf("open memory.lock: %w", fs.ErrExist)
	denied := fmt.Errorf("open memory.lock: %w", fs.ErrPermission)
	other := errors.New("disk on fire")
	for _, tc := range []struct {
		name string
		err  error
		goos string
		want bool
	}{
		{"exists on linux", exist, "linux", true},
		{"exists on windows", exist, "windows", true},
		// A lock file still being deleted reads as "Access is denied" on Windows.
		{"denied on windows", denied, "windows", true},
		{"denied on linux is a real error", denied, "linux", false},
		{"denied on darwin is a real error", denied, "darwin", false},
		{"other error", other, "windows", false},
	} {
		if got := lockHeld(tc.err, tc.goos); got != tc.want {
			t.Errorf("%s: lockHeld = %v, want %v", tc.name, got, tc.want)
		}
	}
}
