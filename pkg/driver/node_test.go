// Copyright (c) 2023 ScyllaDB.

package driver

import (
	"context"
	"testing"

	"github.com/container-storage-interface/spec/lib/go/csi"
	"github.com/scylladb/local-csi-driver/pkg/driver/volume"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestNodeExpandVolume(t *testing.T) {
	t.Parallel()

	mountVolumeCapability := &csi.VolumeCapability{
		AccessType: &csi.VolumeCapability_Mount{
			Mount: &csi.VolumeCapability_MountVolume{},
		},
	}

	for _, tc := range []struct {
		name string

		makeRequest func(t *testing.T, d *driver) *csi.NodeExpandVolumeRequest
		wantCode    codes.Code
	}{
		{
			name: "successful expansion",
			makeRequest: func(t *testing.T, d *driver) *csi.NodeExpandVolumeRequest {
				return &csi.NodeExpandVolumeRequest{
					VolumeId:         volumeTestID,
					VolumePath:       "/mnt/persistent-volumes/" + volumeTestID,
					VolumeCapability: mountVolumeCapability,
					CapacityRange: &csi.CapacityRange{
						RequiredBytes: 2 * volumeStateTestSize,
					},
				}
			},
			wantCode: codes.OK,
		},
		{
			name: "required bytes exceed limit bytes",
			makeRequest: func(t *testing.T, d *driver) *csi.NodeExpandVolumeRequest {
				return &csi.NodeExpandVolumeRequest{
					VolumeId:         volumeTestID,
					VolumePath:       "/mnt/persistent-volumes/" + volumeTestID,
					VolumeCapability: mountVolumeCapability,
					CapacityRange: &csi.CapacityRange{
						RequiredBytes: 2 * volumeStateTestSize,
						LimitBytes:    volumeStateTestSize,
					},
				}
			},
			wantCode: codes.OutOfRange,
		},
		{
			name: "insufficient node capacity",
			makeRequest: func(t *testing.T, d *driver) *csi.NodeExpandVolumeRequest {
				availableCapacity, err := d.volumeManager.GetAvailableCapacity()
				if err != nil {
					t.Fatal(err)
				}

				return &csi.NodeExpandVolumeRequest{
					VolumeId:         volumeTestID,
					VolumePath:       "/mnt/persistent-volumes/" + volumeTestID,
					VolumeCapability: mountVolumeCapability,
					CapacityRange: &csi.CapacityRange{
						RequiredBytes: 2*volumeStateTestSize + availableCapacity + 1,
					},
				}
			},
			wantCode: codes.OutOfRange,
		},
		{
			name: "block volume capability",
			makeRequest: func(t *testing.T, d *driver) *csi.NodeExpandVolumeRequest {
				return &csi.NodeExpandVolumeRequest{
					VolumeId:   volumeTestID,
					VolumePath: "/mnt/persistent-volumes/" + volumeTestID,
					VolumeCapability: &csi.VolumeCapability{
						AccessType: &csi.VolumeCapability_Block{
							Block: &csi.VolumeCapability_BlockVolume{},
						},
					},
					CapacityRange: &csi.CapacityRange{
						RequiredBytes: 2 * volumeStateTestSize,
					},
				}
			},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "unknown volume",
			makeRequest: func(t *testing.T, d *driver) *csi.NodeExpandVolumeRequest {
				return &csi.NodeExpandVolumeRequest{
					VolumeId:         "unknown-volume-uuid",
					VolumePath:       "/mnt/persistent-volumes/unknown-volume-uuid",
					VolumeCapability: mountVolumeCapability,
					CapacityRange: &csi.CapacityRange{
						RequiredBytes: 2 * volumeStateTestSize,
					},
				}
			},
			wantCode: codes.NotFound,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			d, _, workspace := newDriverTestEnv(t)

			if err := d.volumeManager.CreateVolume(volumeTestID, "test-pvc", volumeStateTestSize, volume.MountAccess); err != nil {
				t.Fatalf("can't create volume: %v", err)
			}

			resp, err := d.NodeExpandVolume(context.Background(), tc.makeRequest(t, d))
			if got := status.Code(err); got != tc.wantCode {
				t.Fatalf("expected gRPC code %v, got %v (%v)", tc.wantCode, got, err)
			}
			if tc.wantCode != codes.OK {
				return
			}

			if got := resp.GetCapacityBytes(); got != 2*volumeStateTestSize {
				t.Errorf("expected response capacity %d, got %d", 2*volumeStateTestSize, got)
			}

			sm, err := volume.NewStateManager(workspace)
			if err != nil {
				t.Fatal(err)
			}
			vs := sm.GetVolumeStateByID(volumeTestID)
			if vs == nil {
				t.Fatal("expected the volume state to be persisted")
			}
			if got := vs.Size; got != 2*volumeStateTestSize {
				t.Errorf("expected the persisted volume size %d, got %d", 2*volumeStateTestSize, got)
			}
		})
	}
}
