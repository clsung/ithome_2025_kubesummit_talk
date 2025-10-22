# syntax=docker/dockerfile:1

#########################
# 1. Build stage
#########################
FROM golang:1.24-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .

WORKDIR /src/cmd/gateway
RUN CGO_ENABLED=0 GOOS=linux go build -v -o /bin/gateway .

#########################
# 2. Runtime stage
#########################
FROM alpine:3.20 AS runtime

# de-root
RUN adduser -D -u 10001 app
USER app

COPY --from=build /bin/gateway /bin/gateway

# default redis port 6379
ENV REDIS_URL=redis://redis:6379/0
EXPOSE 8000

ENTRYPOINT ["/bin/gateway"]
