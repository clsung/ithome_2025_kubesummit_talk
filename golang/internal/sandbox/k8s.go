package sandbox

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/utils/pointer"
)

type K8sRunner struct {
	cli *kubernetes.Clientset
	cfg *rest.Config
	ns  string
}

// detectNamespace 依序嘗試 1) 環境變數、2) ServiceAccount 檔案
func detectNamespace() (string, error) {
	// 1. 環境變數覆寫（方便在不同 ns 做 Sandbox）
	if ns := os.Getenv("SANDBOX_NS"); ns != "" {
		if errs := validation.IsDNS1123Label(ns); len(errs) == 0 {
			return ns, nil
		} else {
			return "", errors.New("invalid SANDBOX_NS: " + strings.Join(errs, ","))
		}
	}

	// 2. 預設：讀 ServiceAccount namespace file
	const saFile = "/var/run/secrets/kubernetes.io/serviceaccount/namespace"
	if data, err := os.ReadFile(saFile); err == nil {
		ns := strings.TrimSpace(string(data))
		return ns, nil
	}

	return "", errors.New("cannot detect namespace: set SANDBOX_NS or run inside k8s")
}

func NewK8sRunner() (*K8sRunner, error) {
	cfg, err := rest.InClusterConfig()
	if err != nil {
		return nil, err
	} // 若不在 k8s 會回 error
	ns, err := detectNamespace()
	if err != nil {
		return nil, err
	}
	log.Printf("[sandbox] image: %s", getSandboxImage())
	cli, _ := kubernetes.NewForConfig(cfg)
	return &K8sRunner{cli: cli, cfg: cfg, ns: ns}, nil
}

// buildTar packs main.py & stdin.txt into a tar stream.
func buildTar(code, stdin string) (*bytes.Buffer, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	add := func(name, content string) error {
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if len(content) > 0 {
			if _, err := tw.Write([]byte(content)); err != nil {
				return err
			}
		}
		return nil
	}
	if err := add("main.py", code); err != nil {
		return nil, err
	}
	if err := add("stdin.txt", stdin); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return &buf, nil
}

// getSandboxImage returns the sandbox image from the SANDBOX_IMAGE env var, or a default if unset.
func getSandboxImage() string {
	if img := os.Getenv("SANDBOX_IMAGE"); img != "" {
		return img
	}
	return "python:3.12-alpine"
}

func (k *K8sRunner) Run(code, stdin string) (exit int, stdout, stderr string, err error) {
	ctx := context.TODO()
	start := time.Now()

	// 1. Pack tar + base64 encode for init container
	buf, err := buildTar(code, stdin)
	if err != nil {
		return -1, "", "tar build error", err
	}
	b64 := base64.StdEncoding.EncodeToString(buf.Bytes())
	log.Printf("[sandbox] tar file created %.1fms", time.Since(start).Seconds()*1000)

	// 2. Construct Pod spec with EmptyDir volume & init container
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: "sandbox-",
			Namespace:    k.ns,
			Labels:       map[string]string{"runner": "sandbox"},
		},
		Spec: corev1.PodSpec{
			RestartPolicy:                 corev1.RestartPolicyNever,
			TerminationGracePeriodSeconds: pointer.Int64(5),
			Volumes: []corev1.Volume{{
				Name:         "code",
				VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}},
			}},
			InitContainers: []corev1.Container{{
				Name:  "init-code",
				Image: getSandboxImage(),
				//Image: "busybox",
				Command: []string{"sh", "-c", fmt.Sprintf(`base64 -d <<'EOF' | tar -x -C /code -f -
%s
EOF`, b64)},
				VolumeMounts: []corev1.VolumeMount{{Name: "code", MountPath: "/code"}},
				Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceCPU:    resource.MustParse("25m"),
						corev1.ResourceMemory: resource.MustParse("32Mi"),
					},
					Limits: corev1.ResourceList{
						corev1.ResourceCPU:    resource.MustParse("50m"),
						corev1.ResourceMemory: resource.MustParse("64Mi"),
					},
				},
			}},
			Containers: []corev1.Container{{
				Name:         "runner",
				Image:        getSandboxImage(),
				Command:      []string{"sh", "-c", "python /code/main.py < /code/stdin.txt"},
				VolumeMounts: []corev1.VolumeMount{{Name: "code", MountPath: "/code"}},
				Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceCPU:    resource.MustParse("50m"),
						corev1.ResourceMemory: resource.MustParse("64Mi"),
					},
					Limits: corev1.ResourceList{
						corev1.ResourceCPU:    resource.MustParse("250m"),
						corev1.ResourceMemory: resource.MustParse("256Mi"),
					},
				},
			}},
		},
	}

	p, err := k.cli.CoreV1().Pods(k.ns).Create(ctx, pod, metav1.CreateOptions{})
	if err != nil {
		return -1, "", "create pod", err
	}
	log.Printf("[sandbox] created %.1fms", time.Since(start).Seconds()*1000)
	var scheduled, initDone, running bool

	// 4. wait for completion / failure
	watch, _ := k.cli.CoreV1().Pods(k.ns).Watch(ctx, metav1.SingleObject(p.ObjectMeta))
	//	var phase corev1.PodPhase
	var term *corev1.ContainerStateTerminated
	for ev := range watch.ResultChan() {
		pod := ev.Object.(*corev1.Pod)
		// Scheduled
		if !scheduled && pod.Spec.NodeName != "" {
			scheduled = true
			log.Printf("[sandbox] scheduled %.1fms", time.Since(start).Seconds()*1000)
		}
		// Init done
		if !initDone && pod.Status.InitContainerStatuses != nil &&
			pod.Status.InitContainerStatuses[0].State.Terminated != nil {
			initDone = true
			log.Printf("[sandbox] initDone %.1fms", time.Since(start).Seconds()*1000)
		}
		// Runner running
		if !running && len(pod.Status.ContainerStatuses) > 0 &&
			pod.Status.ContainerStatuses[0].State.Running != nil {
			running = true
			log.Printf("[sandbox] running %.1fms", time.Since(start).Seconds()*1000)
		}
		// Finished
		if len(pod.Status.ContainerStatuses) > 0 &&
			pod.Status.ContainerStatuses[0].State.Terminated != nil {
			term = pod.Status.ContainerStatuses[0].State.Terminated
			log.Printf("[sandbox] finished %.1fms", time.Since(start).Seconds()*1000)
			break
		}
	}

	// 5. fetch logs
	logReq := k.cli.CoreV1().Pods(k.ns).GetLogs(p.Name, &corev1.PodLogOptions{Container: "runner"})
	raw, _ := logReq.Do(ctx).Raw()

	// 6. cleanup (unless KEEP_SANDBOX)
	if os.Getenv("KEEP_SANDBOX") != "true" {
		_ = k.cli.CoreV1().Pods(k.ns).Delete(ctx, p.Name, metav1.DeleteOptions{})
	}

	if term == nil {
		return -1, string(raw), "runner container missing", errors.New("missing termination")
	}
	return int(term.ExitCode), string(raw), term.Message, nil
}
