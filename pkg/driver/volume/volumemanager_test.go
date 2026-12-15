// Copyright (c) 2023 ScyllaDB.

package volume

import (
	"os"
	"path"
	"sync"
	"testing"

	"github.com/scylladb/local-csi-driver/pkg/driver/limit"
)

type setLimitCall struct {
	limitID  uint32
	capacity int64
}

type fakeLimiter struct {
	mut         sync.Mutex
	nextLimitID uint32
	setCalls    []setLimitCall
	removeCalls []uint32
}

var _ limit.Limiter = &fakeLimiter{}

func (l *fakeLimiter) NewLimit(_ string) (uint32, error) {
	l.mut.Lock()
	defer l.mut.Unlock()
	l.nextLimitID++
	return l.nextLimitID, nil
}

func (l *fakeLimiter) SetLimit(limitID uint32, capacity int64) error {
	l.mut.Lock()
	defer l.mut.Unlock()
	l.setCalls = append(l.setCalls, setLimitCall{limitID: limitID, capacity: capacity})
	return nil
}

func (l *fakeLimiter) RemoveLimit(limitID uint32) error {
	l.mut.Lock()
	defer l.mut.Unlock()
	l.removeCalls = append(l.removeCalls, limitID)
	return nil
}

func (l *fakeLimiter) limitSetCalls() []setLimitCall {
	l.mut.Lock()
	defer l.mut.Unlock()
	return append([]setLimitCall{}, l.setCalls...)
}

func (l *fakeLimiter) limitRemoveCalls() []uint32 {
	l.mut.Lock()
	defer l.mut.Unlock()
	return append([]uint32{}, l.removeCalls...)
}

type volumeManagerTestEnv struct {
	volumesDir string
	workspace  string
	sm         *StateManager
	limiter    *fakeLimiter
	vm         *VolumeManager
}

func newVolumeManagerTestEnv(t *testing.T) *volumeManagerTestEnv {
	t.Helper()

	env := &volumeManagerTestEnv{
		volumesDir: t.TempDir(),
		workspace:  t.TempDir(),
		limiter:    &fakeLimiter{},
	}

	sm, err := NewStateManager(env.workspace)
	if err != nil {
		t.Fatal(err)
	}
	env.sm = sm

	vm, err := NewVolumeManager(env.volumesDir, sm, WithLimiter(env.limiter))
	if err != nil {
		t.Fatal(err)
	}
	env.vm = vm

	return env
}

func (env *volumeManagerTestEnv) createVolume(t *testing.T, volID string, size int64) {
	t.Helper()

	if err := env.vm.CreateVolume(volID, "name-"+volID, size, MountAccess); err != nil {
		t.Fatalf("can't create volume %q: %v", volID, err)
	}
}

func TestVolumeManagerDeleteVolume(t *testing.T) {
	t.Parallel()

	t.Run("limit and state are removed", func(t *testing.T) {
		t.Parallel()

		env := newVolumeManagerTestEnv(t)
		env.createVolume(t, "volume-1-uuid", 4096)

		if err := env.vm.DeleteVolume("volume-1-uuid"); err != nil {
			t.Fatalf("can't delete volume: %v", err)
		}

		if removeCalls := env.limiter.limitRemoveCalls(); len(removeCalls) != 1 {
			t.Errorf("expected a single RemoveLimit call, got %v", removeCalls)
		}

		if vs := env.sm.GetVolumeStateByID("volume-1-uuid"); vs != nil {
			t.Errorf("expected the volume state to be gone, got %#v", vs)
		}

		if _, err := os.Stat(path.Join(env.workspace, "volume-1-uuid.json")); !os.IsNotExist(err) {
			t.Errorf("expected the volume state file to be gone, got %v", err)
		}
	})

	t.Run("unknown volume is a no-op", func(t *testing.T) {
		t.Parallel()

		env := newVolumeManagerTestEnv(t)

		if err := env.vm.DeleteVolume("unknown-volume-uuid"); err != nil {
			t.Errorf("expected deletion of an unknown volume to be a no-op, got %v", err)
		}

		if calls := env.limiter.limitRemoveCalls(); len(calls) != 0 {
			t.Errorf("expected no RemoveLimit calls, got %v", calls)
		}
	})

	t.Run("limit is restored when deleting the state fails", func(t *testing.T) {
		t.Parallel()

		env := newVolumeManagerTestEnv(t)
		env.createVolume(t, "volume-1-uuid", 4096)

		// Make the state file remove fail deterministically by replacing it with a
		// non-empty directory.
		statePath := path.Join(env.workspace, "volume-1-uuid.json")
		if err := os.Remove(statePath); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(path.Join(statePath, "child"), 0770); err != nil {
			t.Fatal(err)
		}

		if err := env.vm.DeleteVolume("volume-1-uuid"); err == nil {
			t.Error("expected deleting the volume to fail when the state can't be removed")
		}

		setCalls := env.limiter.limitSetCalls()
		if len(setCalls) != 2 {
			t.Fatalf("expected the limit to be restored by an extra SetLimit call, got %v", setCalls)
		}
		expectedRestore := setLimitCall{limitID: 1, capacity: 4096}
		if got := setCalls[len(setCalls)-1]; got != expectedRestore {
			t.Errorf("expected the last SetLimit call to be %#v, got %#v", expectedRestore, got)
		}

		if vs := env.sm.GetVolumeStateByID("volume-1-uuid"); vs == nil {
			t.Error("expected the volume state to be kept when the state file can't be removed")
		}
	})
}

func TestVolumeManagerCleanupVolumeDir(t *testing.T) {
	t.Parallel()

	t.Run("removes the volume directory and is a no-op when it's missing", func(t *testing.T) {
		t.Parallel()

		env := newVolumeManagerTestEnv(t)
		env.createVolume(t, "volume-1-uuid", 4096)

		if err := env.vm.CleanupVolumeDir("volume-1-uuid"); err != nil {
			t.Fatalf("can't clean up volume directory: %v", err)
		}

		if _, err := os.Stat(path.Join(env.volumesDir, "volume-1-uuid")); !os.IsNotExist(err) {
			t.Errorf("expected the volume directory to be gone, got %v", err)
		}

		// Cleaning up a missing volume directory must not fail.
		if err := env.vm.CleanupVolumeDir("volume-1-uuid"); err != nil {
			t.Errorf("expected cleaning up a missing volume directory to be a no-op, got %v", err)
		}
	})
}
