package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"runner/internal/jobs"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type evalRequest struct {
	Code string `json:"code" binding:"required"`
}

type evalResponse struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exit_code"`
	Status   string `json:"status"`
}

var (
	httpCli   = &http.Client{Timeout: 10 * time.Second} // 共用 client
	workerURL = "http://localhost:8000"                 // myself
)

// POST /eval
func evalHandler(c *gin.Context) {
	var req evalRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// ---------- 1) 送 /execute ----------
	payload, _ := json.Marshal(map[string]string{"code": req.Code})
	resp, err := httpCli.Post(workerURL+"/execute",
		"application/json", bytes.NewReader(payload))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "submit error: " + err.Error()})
		return
	}
	defer resp.Body.Close()

	var job struct {
		JobID string `json:"job_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&job); err != nil || job.JobID == "" {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "no job_id returned"})
		return
	}

	// ---------- 2) 輪詢 /result/<id> ----------
	pollURL := fmt.Sprintf("%s/result/%s", workerURL, job.JobID)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		r, err := httpCli.Get(pollURL) // 預設 10s timeout
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "poll error: " + err.Error()})
			return
		}
		var res struct {
			Stdout   string `json:"stdout"`
			Stderr   string `json:"stderr"`
			ExitCode int    `json:"exit_code"` // 可能是字串
			Status   string `json:"status"`
		}
		_ = json.NewDecoder(r.Body).Decode(&res)
		r.Body.Close()

		switch res.Status {
		case "FINISHED":
			c.JSON(http.StatusOK, evalResponse{
				Stdout: res.Stdout, Stderr: res.Stderr,
				ExitCode: res.ExitCode, Status: res.Status,
			})
			return
		case "ERROR":
			c.JSON(http.StatusOK, evalResponse{
				Stdout: res.Stdout, Stderr: res.Stderr,
				ExitCode: res.ExitCode, Status: res.Status,
			})
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	// ---------- 3) 逾時 ----------
	c.JSON(http.StatusGatewayTimeout, gin.H{"error": "timed out waiting for result"})
}

func main() {
	repo := jobs.NewRepo("redis:6379")
	r := gin.Default()

	r.POST("/execute", func(c *gin.Context) {
		var req struct{ Code, Stdin string }
		_ = c.BindJSON(&req)

		id := uuid.NewString()
		job := &jobs.Job{ID: id, Code: req.Code, Stdin: req.Stdin, Status: "PENDING"}
		_ = repo.Save(c, job)
		_ = repo.Push(c, job)

		c.JSON(http.StatusOK, gin.H{"job_id": id})
	})

	r.GET("/result/:id", func(c *gin.Context) {
		j, err := repo.Get(c, c.Param("id"))
		if err != nil {
			c.JSON(404, gin.H{"error": "not found"})
			return
		}
		c.JSON(200, j)
	})

	r.POST("/eval", evalHandler)

	_ = r.Run(":8000")
}
