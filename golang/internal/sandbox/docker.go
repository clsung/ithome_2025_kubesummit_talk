package sandbox

import (
	"archive/tar"
	"bytes"
	"context"
	"time"

	ctr "github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
	"github.com/docker/docker/pkg/stdcopy"
)

type DockerRunner struct{ cli *client.Client }

func NewDockerRunner() (*DockerRunner, error) {
	cli, err := client.NewClientWithOpts(
		client.FromEnv,
		client.WithAPIVersionNegotiation(),
	)
	if err != nil {
		return nil, err
	}
	return &DockerRunner{cli: cli}, nil
}

func (d *DockerRunner) Run(code, stdin string) (int, string, string, error) {
	ctx := context.Background()

	resp, err := d.cli.ContainerCreate(ctx, &ctr.Config{
		Image:           "python:3.12-alpine",
		Cmd:             []string{"sh", "-c", "python /main.py < /stdin.txt"},
		NetworkDisabled: true,
	}, nil, nil, nil, "")
	if err != nil {
		return -1, "", "create container failed", err
	}
	id := resp.ID
	// pack files
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	add := func(name, content string) {
		h := &tar.Header{Name: name, Mode: 0644, Size: int64(len(content))}
		_ = tw.WriteHeader(h)
		_, _ = tw.Write([]byte(content))
	}
	add("main.py", code)
	add("stdin.txt", stdin)
	_ = tw.Close()

	if err = d.cli.CopyToContainer(ctx, id, "/", &buf, ctr.CopyToContainerOptions{}); err != nil {
		return -1, "", "", err
	}
	if err = d.cli.ContainerStart(ctx, id, ctr.StartOptions{}); err != nil {
		return -1, "", "start failed", err
	}
	stCh, _ := d.cli.ContainerWait(ctx, id, ctr.WaitConditionNotRunning)
	select {
	case st := <-stCh:
		outR, _ := d.cli.ContainerLogs(ctx, id, ctr.LogsOptions{ShowStdout: true, ShowStderr: true})
		var outBuf, errBuf bytes.Buffer
		_, _ = stdcopy.StdCopy(&outBuf, &errBuf, outR)
		_ = d.cli.ContainerRemove(ctx, id, ctr.RemoveOptions{Force: true})
		return int(st.StatusCode), outBuf.String(), errBuf.String(), nil
	case <-time.After(5 * time.Second):
		_ = d.cli.ContainerKill(ctx, id, "SIGKILL")
		return 124, "", "timeout", nil
	}
}
