import redis, json, os, time, tempfile, docker, signal, shutil, uuid, select, subprocess, textwrap

REDIS_URL = os.environ.get("REDIS_URL", "redis://localhost:6379/0")
rdb = redis.Redis.from_url(REDIS_URL, decode_responses=True)

client = docker.from_env()

SANDBOX_IMAGE = "python:3.12-alpine"


def run_code(code: str, stdin: str | None, limits: dict):
    # Create a temporary directory to mount read-only
    #tmpdir = tempfile.mkdtemp(prefix="runner_", dir="/codecache")
    tmpdir = tempfile.mkdtemp(prefix="runner_")
    try:
        src_path = os.path.join(tmpdir, "main.py")
        with open(src_path, "w") as f:
            f.write(code)

        # Create container
        container = client.containers.run(
            SANDBOX_IMAGE,
            ["python", "/code/main.py"],
            volumes={tmpdir: {"bind": "/code", "mode": "ro"}},
            stdin_open=True,
            mem_limit=limits.get("mem_limit", "256m"),
            network_disabled=True,
            security_opt=["no-new-privileges:true"],
            detach=True,
            pids_limit=64,
        )

        if stdin:
            container.exec_run("sh -c 'cat > /tmp/stdin'", stdin=True, socket=True)
        exit_status = container.wait(timeout=limits.get("timeout", 5))
        stdout = container.logs(stdout=True, stderr=False).decode()
        stderr = container.logs(stdout=False, stderr=True).decode()
        return exit_status.get("StatusCode", -1), stdout, stderr
    finally:
        pass


#        shutil.rmtree(tmpdir, ignore_errors=True)


def main():
    print("Worker started. Waiting for jobs...")
    limits = {"timeout": 5, "mem_limit": "256m"}
    while True:
        job_json = rdb.blpop("job_queue", timeout=5)
        if not job_json:
            continue
        _, payload = job_json
        job = json.loads(payload)
        job_id = job["job_id"]
        code = job["code"]
        stdin_data = job.get("stdin") or ""
        rdb.hset(job_id, mapping={"status": "RUNNING"})
        try:
            exit_code, stdout, stderr = run_code(code, stdin_data, limits)
            rdb.hset(
                job_id,
                mapping={
                    "status": "FINISHED" if exit_code == 0 else "ERROR",
                    "exit_code": exit_code,
                    "stdout": stdout,
                    "stderr": stderr,
                },
            )
        except Exception as e:
            rdb.hset(
                job_id,
                mapping={
                    "status": "ERROR",
                    "stderr": str(e),
                },
            )


if __name__ == "__main__":
    main()
