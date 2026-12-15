// Copyright (c) 2023 ScyllaDB.

package driver

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/container-storage-interface/spec/lib/go/csi"
	"github.com/kubernetes-csi/csi-lib-utils/protosanitizer"
	"github.com/scylladb/local-csi-driver/pkg/driver/limit"
	"github.com/scylladb/local-csi-driver/pkg/driver/volume"
	oslices "github.com/scylladb/local-csi-driver/pkg/util/slices"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"k8s.io/klog/v2"
)

func (d *driver) NodeGetCapabilities(ctx context.Context, request *csi.NodeGetCapabilitiesRequest) (*csi.NodeGetCapabilitiesResponse, error) {
	return &csi.NodeGetCapabilitiesResponse{
		Capabilities: []*csi.NodeServiceCapability{
			{
				Type: &csi.NodeServiceCapability_Rpc{
					Rpc: &csi.NodeServiceCapability_RPC{
						Type: csi.NodeServiceCapability_RPC_GET_VOLUME_STATS,
					},
				},
			},
			{
				Type: &csi.NodeServiceCapability_Rpc{
					Rpc: &csi.NodeServiceCapability_RPC{
						Type: csi.NodeServiceCapability_RPC_EXPAND_VOLUME,
					},
				},
			},
		},
	}, nil
}

func (d *driver) NodePublishVolume(ctx context.Context, req *csi.NodePublishVolumeRequest) (*csi.NodePublishVolumeResponse, error) {
	klog.V(4).InfoS("New request", "server", "node", "function", "NodePublishVolume", "request", protosanitizer.StripSecrets(req))

	volumeID := req.GetVolumeId()
	targetPath := req.GetTargetPath()

	if len(targetPath) == 0 {
		return nil, status.Error(codes.InvalidArgument, "Target path not provided")
	}

	volCap := req.GetVolumeCapability()
	if volCap == nil {
		return nil, status.Error(codes.InvalidArgument, "Volume capability not provided")
	}

	err := d.validateVolumeCapabilities([]*csi.VolumeCapability{volCap})
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, fmt.Sprintf("Volume capability not supported: %s", err))
	}

	if volCap.GetMount() == nil {
		return nil, status.Error(codes.InvalidArgument, "Volume capability access type must be mount")
	}

	mountOptions := []string{"bind"}
	if req.GetReadonly() {
		mountOptions = append(mountOptions, "ro")
	}

	for _, mf := range volCap.GetMount().MountFlags {
		mountOptions = append(mountOptions, mf)
	}

	mountOptions = oslices.Unique(mountOptions)

	err = d.volumeManager.Mount(volumeID, targetPath, volCap.GetMount().FsType, mountOptions)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "Failed to publish volume: %v", err)
	}

	return &csi.NodePublishVolumeResponse{}, nil
}

func (d *driver) NodeUnpublishVolume(ctx context.Context, req *csi.NodeUnpublishVolumeRequest) (*csi.NodeUnpublishVolumeResponse, error) {
	klog.V(4).InfoS("New request", "server", "node", "function", "NodeUnpublishVolume", "request", protosanitizer.StripSecrets(req))

	targetPath := req.GetTargetPath()
	if len(targetPath) == 0 {
		return nil, status.Error(codes.InvalidArgument, "Target path not provided")
	}

	err := d.volumeManager.Unmount(targetPath)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "Failed to unmount volume at path %q: %v", targetPath, err)
	}

	return &csi.NodeUnpublishVolumeResponse{}, nil
}

func (d *driver) NodeGetInfo(ctx context.Context, req *csi.NodeGetInfoRequest) (*csi.NodeGetInfoResponse, error) {
	klog.V(4).InfoS("New request", "server", "node", "function", "NodeGetInfo", "request", protosanitizer.StripSecrets(req))

	return &csi.NodeGetInfoResponse{
		NodeId:             d.nodeName,
		MaxVolumesPerNode:  int64(limit.MaxLimits),
		AccessibleTopology: d.getNodeAccessibleTopology(),
	}, nil
}

func (d *driver) NodeGetVolumeStats(ctx context.Context, req *csi.NodeGetVolumeStatsRequest) (*csi.NodeGetVolumeStatsResponse, error) {
	klog.V(4).InfoS("New request", "server", "node", "function", "NodeGetVolumeStats", "request", protosanitizer.StripSecrets(req))

	volumeID := req.GetVolumeId()
	if len(volumeID) == 0 {
		return nil, status.Errorf(codes.InvalidArgument, "VolumeID not provided")
	}

	volumePath := req.GetVolumePath()
	if len(volumePath) == 0 {
		return nil, status.Errorf(codes.InvalidArgument, "VolumePath not provided")
	}

	_, err := os.Lstat(volumePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, status.Errorf(codes.NotFound, "volume path %q does not exist", volumePath)
		}
		return nil, status.Errorf(codes.Internal, "Failed to stat volume %q: %v", volumePath, err)
	}

	volumeStats, err := d.volumeManager.GetVolumeStatistics(volumePath)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "Failed to get volume %q statistics: %v", volumeID, err)
	}

	return &csi.NodeGetVolumeStatsResponse{
		Usage: []*csi.VolumeUsage{
			{
				Available: volumeStats.AvailableBytes,
				Total:     volumeStats.TotalBytes,
				Used:      volumeStats.UsedBytes,
				Unit:      csi.VolumeUsage_BYTES,
			},
			{
				Available: volumeStats.AvailableInodes,
				Total:     volumeStats.TotalInodes,
				Used:      volumeStats.UsedInodes,
				Unit:      csi.VolumeUsage_INODES,
			},
		},
	}, nil

}

func (d *driver) NodeExpandVolume(ctx context.Context, req *csi.NodeExpandVolumeRequest) (*csi.NodeExpandVolumeResponse, error) {
	klog.V(4).InfoS("New request", "server", "node", "function", "NodeExpandVolume", "request", protosanitizer.StripSecrets(req))

	volumeID := req.GetVolumeId()
	if len(volumeID) == 0 {
		return nil, status.Error(codes.InvalidArgument, "Volume ID not provided")
	}

	if len(req.GetVolumePath()) == 0 {
		return nil, status.Error(codes.InvalidArgument, "Volume path not provided")
	}

	if volCap := req.GetVolumeCapability(); volCap != nil && volCap.GetBlock() != nil {
		return nil, status.Error(codes.InvalidArgument, "Expansion of block volumes is not supported")
	}

	if d.volumeManager.GetVolumeStateByID(volumeID) == nil {
		return nil, status.Errorf(codes.NotFound, "Volume %q not found", volumeID)
	}

	capRange := req.GetCapacityRange()
	if capRange == nil {
		return nil, status.Error(codes.InvalidArgument, "Capacity range not provided")
	}

	newSize := capRange.GetRequiredBytes()
	if limitBytes := capRange.GetLimitBytes(); limitBytes > 0 && newSize > limitBytes {
		return nil, status.Errorf(codes.OutOfRange, "Required bytes %d exceed limit bytes %d", newSize, limitBytes)
	}

	d.mut.Lock()
	defer d.mut.Unlock()

	size, err := d.volumeManager.ExpandVolume(volumeID, newSize)
	if err != nil {
		switch {
		case errors.Is(err, volume.ErrVolumeNotFound):
			return nil, status.Errorf(codes.NotFound, "Volume %q not found", volumeID)
		case errors.Is(err, volume.ErrInsufficientCapacity):
			return nil, status.Errorf(codes.OutOfRange, "Can't expand volume: %v", err)
		default:
			return nil, status.Errorf(codes.Internal, "Can't expand volume: %v", err)
		}
	}

	return &csi.NodeExpandVolumeResponse{
		CapacityBytes: size,
	}, nil
}
