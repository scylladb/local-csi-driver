// Copyright (c) 2023 ScyllaDB.

package driver

import (
	"testing"

	"github.com/scylladb/local-csi-driver/pkg/driver/volume"
)

const (
	volumeStateTestSize = 4 * 1024
	volumeTestID        = "pvc-test-uuid"
	siblingVolumeTestID = "pvc-sibling-uuid"
)

func newDriverTestEnv(t *testing.T) (d *driver, volumesDir, workspace string) {
	t.Helper()

	workspace = t.TempDir()
	volumesDir = t.TempDir()

	sm, err := volume.NewStateManager(workspace)
	if err != nil {
		t.Fatal(err)
	}

	vm, err := volume.NewVolumeManager(volumesDir, sm)
	if err != nil {
		t.Fatal(err)
	}

	d = NewDriver("local.csi.scylladb.com", "test", "test-node", vm)

	return d, volumesDir, workspace
}
