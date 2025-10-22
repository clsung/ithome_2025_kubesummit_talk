package main

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"log"
	"time"

	"runner/internal/jobs"
	"runner/internal/sandbox"

	container "github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
	"github.com/moby/moby/pkg/stdcopy"
)

func chooseRunner() sandbox.Runner {
	// if k8s
	if r, err := sandbox.NewK8sRunner(); err == nil {
		log.Print("using K8s runner")
		return r
	}
	// else docker
	if r, err := sandbox.NewDockerRunner(); err == nil {
		log.Print("using Docker runner")
		return r
	}
	log.Fatal("no runnable backend found")
	return nil
}

func main() {
	ctx := context.Background()
	repo := jobs.NewRepo("redis:6379")
	runner := chooseRunner()

	for {
		job, _ := repo.Pop(ctx)
		job.Status = "RUNNING"
		_ = repo.Save(ctx, job)

		exit, out, errOut, err := runner.Run(job.Code, job.Stdin)
		job.Exit, job.Stdout, job.Stderr = exit, out, errOut
		job.Status = "FINISHED"
		if err != nil {
			job.Status = "ERROR"
			log.Printf("Exit: %d, Err: %v", exit, err)
		}
		_ = repo.Save(ctx, job)
	}
}

func runInSandbox(ctx context.Context, cli *client.Client, code, stdin string) (int, string, string) {
	// 1. 建立容器 (無 volume, 全用 put_archive)
	resp, err := cli.ContainerCreate(ctx, &container.Config{
		Image:           "python:3.12-alpine",
		Cmd:             []string{"sh", "-c", "python /main.py < /stdin.txt"},
		NetworkDisabled: true,
	}, nil, nil, nil, "")
	if err != nil {
		fmt.Println(err.Error())
		return 2, err.Error(), "create container failed"
	}

	// 2. 準備 tar stream
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	writeFile := func(name, content string) {
		hdr := &tar.Header{Name: name, Mode: 0644, Size: int64(len(content))}
		_ = tw.WriteHeader(hdr)
		_, _ = tw.Write([]byte(content))
	}
	fmt.Println(code)
	writeFile("main.py", code)
	writeFile("stdin.txt", stdin)
	_ = tw.Close()

	_ = cli.CopyToContainer(ctx, resp.ID, "/", &buf, container.CopyToContainerOptions{})

	// 3. 啟動 + 等待
	if err := cli.ContainerStart(ctx, resp.ID, container.StartOptions{}); err != nil {
		fmt.Println(err.Error())
		return 1, err.Error(), "start failed"
	}

	statusCh, _ := cli.ContainerWait(ctx, resp.ID, "")
	select {
	case st := <-statusCh:
		reader, err := cli.ContainerLogs(ctx, resp.ID, container.LogsOptions{ShowStdout: true, ShowStderr: true})
		if err != nil {
			fmt.Println(err.Error())
		}
		var outBuf, errBuf bytes.Buffer
		/*
			all, err := io.ReadAll(out)
			if err != nil {
				fmt.Println(err.Error())
			}
		*/
		_, _ = stdcopy.StdCopy(&outBuf, &errBuf, reader) // stript 8-byte header
		_ = cli.ContainerRemove(ctx, resp.ID, container.RemoveOptions{Force: true})
		return int(st.StatusCode), outBuf.String(), errBuf.String()
	case <-time.After(5 * time.Second):
		_ = cli.ContainerKill(ctx, resp.ID, "SIGKILL")
		return 124, "", "timeout"
	}
}
