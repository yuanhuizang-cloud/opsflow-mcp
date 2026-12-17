package bridge

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestAcquireInstanceLockAllowsOnlyOneOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bridge.lock")
	firstRelease, err := acquireInstanceLock(path)
	if err != nil {
		t.Fatalf("acquire first lock: %v", err)
	}
	firstHeld := true
	defer func() {
		if firstHeld {
			_ = firstRelease()
		}
	}()

	if _, err := acquireInstanceLock(path); !errors.Is(err, ErrInstanceAlreadyRunning) {
		t.Fatalf("second acquisition error = %v, want %v", err, ErrInstanceAlreadyRunning)
	}

	if err := firstRelease(); err != nil {
		t.Fatalf("release first lock: %v", err)
	}
	firstHeld = false
	secondRelease, err := acquireInstanceLock(path)
	if err != nil {
		t.Fatalf("acquire lock after release: %v", err)
	}
	defer secondRelease()
}
