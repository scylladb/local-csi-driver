// Copyright (c) 2023 ScyllaDB.

package driver

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/container-storage-interface/spec/lib/go/csi"
	"github.com/scylladb/local-csi-driver/pkg/driver/volume"
)

func TestControllerDeleteVolume(t *testing.T) {
	t.Parallel()

	setupEnv := func(t *testing.T) (*driver, string, string) {
		t.Helper()

		d, volumesDir, workspace := newDriverTestEnv(t)

		for _, volID := range []string{siblingVolumeTestID, volumeTestID} {
			if err := d.volumeManager.CreateVolume(volID, "name-"+volID, volumeStateTestSize, volume.MountAccess); err != nil {
				t.Fatalf("can't create volume %q: %v", volID, err)
			}
		}

		return d, volumesDir, workspace
	}

	t.Run("removes the volume directory", func(t *testing.T) {
		t.Parallel()

		d, volumesDir, workspace := setupEnv(t)

		volumeDir := filepath.Join(volumesDir, volumeTestID)
		if _, err := os.Stat(volumeDir); err != nil {
			t.Fatalf("expected the volume directory to exist before the removal: %v", err)
		}

		resp, err := d.DeleteVolume(context.Background(), &csi.DeleteVolumeRequest{VolumeId: volumeTestID})
		if err != nil {
			t.Fatalf("can't delete volume: %v", err)
		}
		if resp == nil {
			t.Fatal("expected a response, got nil")
		}

		if _, err := os.Stat(volumeDir); !os.IsNotExist(err) {
			t.Errorf("expected the volume directory to be gone, got %v", err)
		}

		sm, err := volume.NewStateManager(workspace)
		if err != nil {
			t.Fatal(err)
		}
		if vs := sm.GetVolumeStateByID(volumeTestID); vs != nil {
			t.Errorf("expected the volume state to be gone, got %#v", vs)
		}
	})

	t.Run("unknown volume is a no-op", func(t *testing.T) {
		t.Parallel()

		d, volumesDir, _ := setupEnv(t)

		resp, err := d.DeleteVolume(context.Background(), &csi.DeleteVolumeRequest{VolumeId: "unknown-volume-uuid"})
		if err != nil {
			t.Fatalf("expected deleting an unknown volume to succeed, got %v", err)
		}
		if resp == nil {
			t.Fatal("expected a response, got nil")
		}

		for _, volID := range []string{siblingVolumeTestID, volumeTestID} {
			if _, err := os.Stat(filepath.Join(volumesDir, volID)); err != nil {
				t.Errorf("expected the volume directory of %q to be left in place, got %v", volID, err)
			}
			if vs := d.volumeManager.GetVolumeStateByID(volID); vs == nil {
				t.Errorf("expected the volume state of %q to be left in place", volID)
			}
		}

		orphanDir := filepath.Join(volumesDir, "orphan-dir")
		if err := os.Mkdir(orphanDir, 0o770); err != nil {
			t.Fatal(err)
		}

		if _, err := d.DeleteVolume(context.Background(), &csi.DeleteVolumeRequest{VolumeId: "orphan-dir"}); err != nil {
			t.Fatalf("expected deleting a volume without state to succeed, got %v", err)
		}
		if _, err := os.Stat(orphanDir); err != nil {
			t.Errorf("expected the directory of a volume without state to be left in place, got %v", err)
		}
	})
}
