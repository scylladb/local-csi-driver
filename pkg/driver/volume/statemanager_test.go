// Copyright (c) 2023 ScyllaDB.

package volume

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"reflect"
	"syscall"
	"testing"
)

func writeVolumeState(path string, volumeState *VolumeState) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("can't open file at %q: %w", path, err)
	}
	defer f.Close()

	err = json.NewEncoder(f).Encode(volumeState)
	if err != nil {
		return fmt.Errorf("can't encode volume state: %w", err)
	}

	return nil
}

func newVolumeState(id, name string) *VolumeState {
	return &VolumeState{
		ID:      id,
		Name:    name,
		LimitID: 1,
		Size:    1024,
	}
}

func failNextDirectorySync(sm *StateManager) error {
	syncErr := errors.New("directory sync failed")
	sm.syncDir = func(string) error {
		sm.syncDir = syncStateDir // Allow the rollback to sync.
		return syncErr
	}
	return syncErr
}

func TestSaveVolumeStateRollsBackOnDirectorySyncFailure(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	sm, err := NewStateManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	vs := newVolumeState("volume-1-uuid", "volume-1")
	syncErr := failNextDirectorySync(sm)
	if err := sm.SaveVolumeState(vs); !errors.Is(err, syncErr) {
		t.Fatalf("expected directory sync failure, got %v", err)
	}
	if _, err := os.Stat(sm.getVolumeStatePath(vs.ID)); !os.IsNotExist(err) {
		t.Fatalf("expected no state file after failed create, got %v", err)
	}
	reloaded, err := NewStateManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, manager := range []*StateManager{sm, reloaded} {
		if manager.GetVolumeStateByID(vs.ID) != nil || manager.GetTotalVolumesSize() != 0 {
			t.Error("failed create left a volume in state")
		}
	}
}

func TestUpdateVolumeSizePreservesStateOnWriteFailure(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		fail func(*testing.T, *StateManager, string) error
	}{
		{
			name: "temporary file creation fails",
			fail: func(t *testing.T, sm *StateManager, id string) error {
				if err := os.Mkdir(sm.getVolumeStatePath(id)+".tmp", 0700); err != nil {
					t.Fatal(err)
				}
				return syscall.EISDIR
			},
		},
		{
			name: "directory sync fails after rename",
			fail: func(_ *testing.T, sm *StateManager, _ string) error {
				return failNextDirectorySync(sm)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			sm, err := NewStateManager(dir)
			if err != nil {
				t.Fatal(err)
			}
			vs := newVolumeState("volume-1-uuid", "volume-1")
			original := *vs
			if err := sm.SaveVolumeState(vs); err != nil {
				t.Fatal(err)
			}
			wantErr := tc.fail(t, sm, vs.ID)
			if err := sm.UpdateVolumeSize(vs.ID, 2*vs.Size); !errors.Is(err, wantErr) {
				t.Fatalf("expected %v, got %v", wantErr, err)
			}
			reloaded, err := NewStateManager(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, manager := range []*StateManager{sm, reloaded} {
				if got := manager.GetVolumeStateByID(original.ID); got == nil || *got != original {
					t.Errorf("expected original state %+v, got %+v", original, got)
				}
				if got := manager.GetTotalVolumesSize(); got != original.Size {
					t.Errorf("expected total size %d, got %d", original.Size, got)
				}
			}
		})
	}
}

func TestStateManagerUpdateVolumeSize(t *testing.T) {
	t.Parallel()

	t.Run("size update is persisted and accounted in the total volumes size", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()

		vs := newVolumeState("volume-1-uuid", "volume-1")
		err := writeVolumeState(path.Join(dir, "volume-1-uuid.json"), vs)
		if err != nil {
			t.Fatalf("can't write initial state: %v", err)
		}

		sm, err := NewStateManager(dir)
		if err != nil {
			t.Fatal(err)
		}

		if err := sm.UpdateVolumeSize("volume-1-uuid", 2048); err != nil {
			t.Fatalf("can't update volume size: %v", err)
		}

		if got := sm.GetVolumeStateByID("volume-1-uuid").Size; got != 2048 {
			t.Errorf("expected updated volume size to be %d, got %d", 2048, got)
		}

		if got := sm.GetTotalVolumesSize(); got != 2048 {
			t.Errorf("expected total volumes size to account for the update, got %d, want %d", got, 2048)
		}

		fsVs, err := parseVolumeStateFile(path.Join(dir, "volume-1-uuid.json"))
		if err != nil {
			t.Fatalf("can't parse persisted state file: %v", err)
		}
		if fsVs.Size != 2048 {
			t.Errorf("expected persisted volume size to be %d, got %d", 2048, fsVs.Size)
		}
	})

	t.Run("size update fails for an unknown volume", func(t *testing.T) {
		t.Parallel()

		sm, err := NewStateManager(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}

		err = sm.UpdateVolumeSize("unknown-volume-uuid", 2048)
		if err == nil {
			t.Error("expected an error for size update of an unknown volume")
		}
	})
}

func TestStateManager(t *testing.T) {
	t.Parallel()

	tt := []struct {
		name          string
		existingFiles map[string]*VolumeState
		trigger       func(sm *StateManager) error
		check         func(dir string, st *StateManager) error
	}{
		{
			name: "existing state is preloaded",
			existingFiles: map[string]*VolumeState{
				"volume-1-uuid.json": newVolumeState("volume-1-uuid", "volume-1"),
			},
			trigger: func(sm *StateManager) error {
				return nil
			},
			check: func(dir string, sm *StateManager) error {
				expectedState := newVolumeState("volume-1-uuid", "volume-1")
				vs := sm.GetVolumeStateByID("volume-1-uuid")
				if !reflect.DeepEqual(vs, expectedState) {
					return fmt.Errorf("expected %#v, got %#v", expectedState, vs)
				}
				return nil
			},
		},
		{
			name:          "returns nil state when volume is unknown",
			existingFiles: map[string]*VolumeState{},
			trigger: func(sm *StateManager) error {
				return nil
			},
			check: func(dir string, st *StateManager) error {
				vs := st.GetVolumeStateByID("volume-1-uuid")
				if vs != nil {
					return fmt.Errorf("expected nil, got %#v", vs)
				}

				vs = st.GetVolumeStateByName("volume-1")
				if vs != nil {
					return fmt.Errorf("expected nil, got %#v", vs)
				}
				return nil
			},
		},
		{
			name: "state information is lost on delete",
			existingFiles: map[string]*VolumeState{
				"volume-1-uuid.json": newVolumeState("volume-1-uuid", "volume-1"),
			},
			trigger: func(sm *StateManager) error {
				return sm.DeleteVolumeState("volume-1-uuid")
			},
			check: func(dir string, sm *StateManager) error {
				vs := sm.GetVolumeStateByID("volume-1-uuid")
				if vs != nil {
					return fmt.Errorf("expected nil volume state, got %#v", vs)
				}

				stateFilePath := path.Join(dir, "volume-1-uuid.json")
				_, err := os.Stat(stateFilePath)
				if !os.IsNotExist(err) {
					return fmt.Errorf("expected volume state file to be deleted from %q, but it exists", stateFilePath)
				}

				return nil
			},
		},
		{
			name: "state information is propagated to fs",
			existingFiles: map[string]*VolumeState{
				"volume-1-uuid.json": newVolumeState("volume-1-uuid", "volume-1"),
			},
			trigger: func(sm *StateManager) error {
				vs := newVolumeState("volume-1-uuid", "volume-1")
				vs.Size = 666
				return sm.SaveVolumeState(vs)
			},
			check: func(dir string, sm *StateManager) error {
				expectedVs := newVolumeState("volume-1-uuid", "volume-1")
				expectedVs.Size = 666

				vs := sm.GetVolumeStateByID("volume-1-uuid")
				if vs == nil {
					return fmt.Errorf("expected non-nil volume state, got nil")
				}

				if !reflect.DeepEqual(expectedVs, vs) {
					return fmt.Errorf("expected %#v, got %#v", expectedVs, vs)
				}

				stateFilePath := path.Join(dir, "volume-1-uuid.json")
				stateFile, err := os.Open(stateFilePath)
				if err != nil {
					return fmt.Errorf("can't open file %q: %w", stateFilePath, err)
				}
				defer stateFile.Close()

				fsVs := &VolumeState{}
				err = json.NewDecoder(stateFile).Decode(fsVs)
				if err != nil {
					return fmt.Errorf("can't decode state file from fs %q: %w", stateFilePath, err)
				}

				if !reflect.DeepEqual(expectedVs, fsVs) {
					return fmt.Errorf("expected %#v at %q, got %#v", expectedVs, stateFilePath, vs)
				}

				return nil
			},
		},
		{
			name: "GetVolumeStateByName queries volume state by name",
			existingFiles: map[string]*VolumeState{
				"volume-1-uuid.json": newVolumeState("volume-1-uuid", "volume-1"),
			},
			trigger: func(st *StateManager) error {
				return nil
			},
			check: func(dir string, sm *StateManager) error {
				expectedState := newVolumeState("volume-1-uuid", "volume-1")
				vs := sm.GetVolumeStateByName("volume-1")
				if !reflect.DeepEqual(vs, expectedState) {
					return fmt.Errorf("expected %#v, got %#v", expectedState, vs)
				}
				return nil
			},
		},
		{
			name: "GetTotalVolumesSize returns accumulated known volume sizes",
			existingFiles: map[string]*VolumeState{
				"volume-1-uuid.json": newVolumeState("volume-1-uuid", "volume-1"),
				"volume-2-uuid.json": newVolumeState("volume-2-uuid", "volume-2"),
			},
			trigger: func(st *StateManager) error {
				return nil
			},
			check: func(dir string, sm *StateManager) error {
				totalSize := sm.GetTotalVolumesSize()
				expectedTotalSize := newVolumeState("", "").Size * 2
				if totalSize != expectedTotalSize {
					return fmt.Errorf("expected total volumes size %d, got %d", expectedTotalSize, totalSize)
				}
				return nil
			},
		},
	}

	for i := range tt {
		tc := tt[i]
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tempDir, err := os.MkdirTemp(os.TempDir(), "state-manager-")
			defer os.RemoveAll(tempDir)

			for fileName, vs := range tc.existingFiles {
				filePath := path.Join(tempDir, fileName)
				err = writeVolumeState(filePath, vs)
				if err != nil {
					t.Fatalf("can't write initial state to file %q: %v", filePath, err)
				}
			}

			sm, err := NewStateManager(tempDir)
			if err != nil {
				t.Fatal(err)
			}

			err = tc.trigger(sm)
			if err != nil {
				t.Fatal(err)
			}

			err = tc.check(tempDir, sm)
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
