package jobs

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/redis/go-redis/v9"
)

func mustAtoi(s string) int {
	i, _ := strconv.Atoi(s) // 轉失敗就回 0
	return i
}

type Repo struct {
	rdb *redis.Client
	key string // list key, e.g. "job_queue"
}

func NewRepo(addr string) *Repo {
	return &Repo{
		rdb: redis.NewClient(&redis.Options{Addr: addr}),
		key: "job_queue",
	}
}

func (r *Repo) Push(ctx context.Context, j *Job) error {
	b, _ := json.Marshal(j)
	return r.rdb.LPush(ctx, r.key, b).Err()
}

func (r *Repo) Pop(ctx context.Context) (*Job, error) {
	res, err := r.rdb.BRPop(ctx, 0, r.key).Result()
	if err != nil {
		return nil, err
	}
	var j Job
	_ = json.Unmarshal([]byte(res[1]), &j)
	return &j, nil
}

// 存狀態到 hash：job:{id}
func (r *Repo) Save(ctx context.Context, j *Job) error {
	return r.rdb.HSet(ctx, "job:"+j.ID, map[string]any{
		"status": j.Status, "stdout": j.Stdout,
		"stderr": j.Stderr, "exit_code": j.Exit,
	}).Err()
}

func (r *Repo) Get(ctx context.Context, id string) (*Job, error) {
	m, err := r.rdb.HGetAll(ctx, "job:"+id).Result()
	if err != nil {
		return nil, err
	}
	return &Job{
		ID: id, Status: m["status"], Stdout: m["stdout"],
		Stderr: m["stderr"], Exit: mustAtoi(m["exit_code"]),
	}, nil
}
