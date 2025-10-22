# Python Code Runner (Docker Compose)

This minimal setup lets you submit Python code via an HTTP API, executes it in a sandboxed container, and retrieves the result.

## Prerequisites
- Docker
- Docker Compose
- Kubenates

## Build images & start services

### Docker

#### in python/ or golang/

`% docker compose up`

### K8S

#### in golang/

`% kubectl apply -f k8s-deploy.yaml`

#### k8s pre-Usage

`kubectl port-forward -n code-runner svc/code-runner 9487:8000`


### Usage

```bash
# 1. Submit code
curl -X POST http://localhost:8000/execute \
     -H 'Content-Type: application/json' \
     -d '{"code":"print(\"hello, world!\")"}'

# Response: {"job_id":"<uuid>"}

# 2. Poll result
curl http://localhost:8000/result/<uuid>
```

or refer to `test.sh`
