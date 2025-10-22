# syntax=docker/dockerfile:1

#########################
# 1. Build stage
#########################
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .

WORKDIR /src/cmd/worker
RUN CGO_ENABLED=0 GOOS=linux go build -v -o /bin/worker .

#########################
# 2. Runtime stage
#########################
FROM alpine:3.20 AS runtime

COPY --from=build /bin/worker /bin/worker

# Worker need /var/run/docker.sock to access host docker
VOLUME ["/var/run/docker.sock"]
ENV REDIS_URL=redis://redis:6379/0

ENTRYPOINT ["/bin/worker"]
