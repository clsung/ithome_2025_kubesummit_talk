package jobs

type Job struct {
	ID     string `json:"job_id"`
	Code   string `json:"code"`
	Stdin  string `json:"stdin,omitempty"`
	Status string `json:"status"` // PENDING / RUNNING / FINISHED / ERROR
	Stdout string `json:"stdout,omitempty"`
	Stderr string `json:"stderr,omitempty"`
	Exit   int    `json:"exit_code,omitempty"`
}
