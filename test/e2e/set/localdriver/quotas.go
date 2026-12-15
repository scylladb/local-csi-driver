// Copyright (c) 2023 ScyllaDB.

package localdriver

import (
	"context"
	"fmt"
	"path/filepath"

	g "github.com/onsi/ginkgo/v2"
	o "github.com/onsi/gomega"
	ginkgotest "github.com/scylladb/local-csi-driver/pkg/test/ginkgo"
	corev1 "k8s.io/api/core/v1"
	apiresource "k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kubeframework "k8s.io/kubernetes/test/e2e/framework"
	e2epod "k8s.io/kubernetes/test/e2e/framework/pod"
	e2evolume "k8s.io/kubernetes/test/e2e/framework/volume"
	storageframework "k8s.io/kubernetes/test/e2e/storage/framework"
	"k8s.io/kubernetes/test/e2e/storage/testsuites"
	admissionapi "k8s.io/pod-security-admission/api"
	"k8s.io/utils/pointer"
)

const (
	mountPath = "/mnt"
	quota     = storageframework.MinFileSize
)

var _ = g.Describe("XFS Quotas", ginkgotest.LocalCSIDriverLabel, func() {
	defer g.GinkgoRecover()

	d := &localCsiDriver{}

	f := kubeframework.NewFrameworkWithCustomTimeouts("quotas", storageframework.GetDriverTimeouts(d))
	f.NamespacePodSecurityEnforceLevel = admissionapi.LevelPrivileged

	g.It("should fail to write data when volume quota is already reached", func() {
		ctx, ctxCancel := context.WithCancel(context.Background())
		defer ctxCancel()

		frameworkTestConfig := d.PrepareTest(ctx, f)

		testPattern := storageframework.TestPattern{
			Name:    "quotas",
			VolType: storageframework.DynamicPV,
			FsType:  "xfs",
		}
		testVolumeSizeRange := e2evolume.SizeRange{Min: fmt.Sprintf("%d", quota)}
		resource := storageframework.CreateVolumeResource(ctx, d, frameworkTestConfig, testPattern, testVolumeSizeRange)
		o.Expect(resource.VolSource).NotTo(o.BeNil())
		defer func() {
			cleanupCtx, cleanupCtxCancel := context.WithCancel(context.Background())
			defer cleanupCtxCancel()
			err := resource.CleanupResource(cleanupCtx)
			o.Expect(err).NotTo(o.HaveOccurred())
		}()

		testConfig := storageframework.ConvertTestConfig(frameworkTestConfig)

		initFile := filepath.Join(mountPath, "quota-size-file")
		initCmd := fmt.Sprintf("dd if=/dev/urandom bs=%d count=%d iflag=fullblock of=%s", storageframework.MinFileSize, quota/storageframework.MinFileSize, initFile)
		clientPod := makePodSpec(testConfig, initCmd, *resource.VolSource)

		g.By(fmt.Sprintf("starting %s", clientPod.Name))
		clientPod, err := f.ClientSet.CoreV1().Pods(testConfig.Namespace).Create(ctx, clientPod, metav1.CreateOptions{})
		o.Expect(err).NotTo(o.HaveOccurred())
		defer func() {
			g.By("deleting test pod")
			cleanupCtx, cleanupCtxCancel := context.WithCancel(context.Background())
			defer cleanupCtxCancel()
			err = e2epod.DeletePodWithWait(cleanupCtx, f.ClientSet, clientPod)
			o.Expect(err).NotTo(o.HaveOccurred())
		}()

		err = e2epod.WaitTimeoutForPodRunningInNamespace(ctx, f.ClientSet, clientPod.Name, clientPod.Namespace, f.Timeouts.PodStart)
		o.Expect(err).NotTo(o.HaveOccurred())

		testFile := filepath.Join(mountPath, fmt.Sprintf("io-%d", storageframework.MinFileSize))

		g.By(fmt.Sprintf("writing %d bytes to test file %s", storageframework.MinFileSize, testFile))
		writeCmd := fmt.Sprintf("dd if=%s bs=%d count=1 of=%s", initFile, storageframework.MinFileSize, testFile)
		_, stderr, err := e2epod.ExecShellInPodWithFullOutput(ctx, f, clientPod.Name, writeCmd)
		o.Expect(err).To(o.HaveOccurred())
		o.Expect(stderr).To(o.Or(o.ContainSubstring("quota exceeded"), o.ContainSubstring("No space left on device")))
	})

	g.It("should allow writing beyond the original quota after the volume is expanded", func() {
		ctx, ctxCancel := context.WithCancel(context.Background())
		defer ctxCancel()

		frameworkTestConfig := d.PrepareTest(ctx, f)

		testPattern := storageframework.TestPattern{
			Name:           "quotas-expansion",
			VolType:        storageframework.DynamicPV,
			FsType:         "xfs",
			AllowExpansion: true,
		}
		testVolumeSizeRange := e2evolume.SizeRange{Min: fmt.Sprintf("%d", quota)}
		resource := storageframework.CreateVolumeResource(ctx, d, frameworkTestConfig, testPattern, testVolumeSizeRange)
		o.Expect(resource.VolSource).NotTo(o.BeNil())
		o.Expect(resource.Pvc).NotTo(o.BeNil())
		defer func() {
			cleanupCtx, cleanupCtxCancel := context.WithCancel(context.Background())
			defer cleanupCtxCancel()
			err := resource.CleanupResource(cleanupCtx)
			o.Expect(err).NotTo(o.HaveOccurred())
		}()

		testConfig := storageframework.ConvertTestConfig(frameworkTestConfig)

		initFile := filepath.Join(mountPath, "quota-size-file")
		initCmd := fmt.Sprintf("dd if=/dev/urandom bs=%d count=%d iflag=fullblock of=%s", storageframework.MinFileSize, quota/storageframework.MinFileSize, initFile)
		clientPod := makePodSpec(testConfig, initCmd, *resource.VolSource)

		g.By(fmt.Sprintf("starting %s", clientPod.Name))
		clientPod, err := f.ClientSet.CoreV1().Pods(testConfig.Namespace).Create(ctx, clientPod, metav1.CreateOptions{})
		o.Expect(err).NotTo(o.HaveOccurred())
		defer func() {
			g.By("deleting test pod")
			cleanupCtx, cleanupCtxCancel := context.WithCancel(context.Background())
			defer cleanupCtxCancel()
			err = e2epod.DeletePodWithWait(cleanupCtx, f.ClientSet, clientPod)
			o.Expect(err).NotTo(o.HaveOccurred())
		}()

		err = e2epod.WaitTimeoutForPodRunningInNamespace(ctx, f.ClientSet, clientPod.Name, clientPod.Namespace, f.Timeouts.PodStart)
		o.Expect(err).NotTo(o.HaveOccurred())

		newSize := apiresource.MustParse(fmt.Sprintf("%d", 2*quota))
		g.By(fmt.Sprintf("expanding the volume to %s", newSize.String()))
		pvc, err := testsuites.ExpandPVCSize(ctx, resource.Pvc, newSize, f.ClientSet)
		o.Expect(err).NotTo(o.HaveOccurred())

		err = testsuites.WaitForControllerVolumeResize(ctx, pvc, f.ClientSet, f.Timeouts.ClaimProvision)
		o.Expect(err).NotTo(o.HaveOccurred())

		pvc, err = testsuites.WaitForFSResize(ctx, pvc, f.ClientSet)
		o.Expect(err).NotTo(o.HaveOccurred())
		o.Expect(pvc.Status.Capacity.Storage().Cmp(newSize)).To(o.BeNumerically(">=", 0))

		testFile := filepath.Join(mountPath, fmt.Sprintf("io-%d", storageframework.MinFileSize))
		g.By(fmt.Sprintf("writing %d bytes beyond the original quota to %s", storageframework.MinFileSize, testFile))
		writeCmd := fmt.Sprintf("dd if=%s bs=%d count=1 of=%s conv=fsync", initFile, storageframework.MinFileSize, testFile)
		_, stderr, err := e2epod.ExecShellInPodWithFullOutput(ctx, f, clientPod.Name, writeCmd)
		o.Expect(err).NotTo(o.HaveOccurred(), stderr)

		overflowFile := filepath.Join(mountPath, "overflow")
		g.By(fmt.Sprintf("writing %d bytes beyond the expanded quota to %s", storageframework.MinFileSize, overflowFile))
		writeCmd = fmt.Sprintf("dd if=%s bs=%d count=1 of=%s conv=fsync", initFile, storageframework.MinFileSize, overflowFile)
		_, stderr, err = e2epod.ExecShellInPodWithFullOutput(ctx, f, clientPod.Name, writeCmd)
		o.Expect(err).To(o.HaveOccurred())
		o.Expect(stderr).To(o.Or(o.ContainSubstring("quota exceeded"), o.ContainSubstring("No space left on device")))
	})
})

func makePodSpec(config e2evolume.TestConfig, initCmd string, volSrc corev1.VolumeSource) *corev1.Pod {
	volName := fmt.Sprintf("volume-%s", config.Namespace)
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: config.Prefix + "-client",
		},
		Spec: corev1.PodSpec{
			InitContainers: func() []corev1.Container {
				if len(initCmd) == 0 {
					return nil
				}
				return []corev1.Container{
					{
						Name:  config.Prefix + "-init",
						Image: e2epod.GetDefaultTestImage(),
						Command: []string{
							"/bin/sh",
							"-c",
							initCmd,
						},
						VolumeMounts: []corev1.VolumeMount{
							{
								Name:      volName,
								MountPath: mountPath,
							},
						},
					},
				}
			}(),
			Containers: []corev1.Container{
				{
					Name:  config.Prefix + "-client",
					Image: e2epod.GetDefaultTestImage(),
					Command: []string{
						"/bin/sh",
						"-c",
						"sleep 3600",
					},
					VolumeMounts: []corev1.VolumeMount{
						{
							Name:      volName,
							MountPath: mountPath,
						},
					},
				},
			},
			TerminationGracePeriodSeconds: pointer.Int64(1),
			Volumes: []corev1.Volume{
				{
					Name:         volName,
					VolumeSource: volSrc,
				},
			},
			// Fail if init container fails
			RestartPolicy: corev1.RestartPolicyNever,
		},
	}

	e2epod.SetNodeSelection(&pod.Spec, config.ClientNodeSelection)
	return pod
}
