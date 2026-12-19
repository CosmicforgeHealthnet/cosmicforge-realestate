package domainkit

import "time"

type SweepObservation struct {
	Operation   string     `json:"operation"`
	Attempts    int64      `json:"attempts"`
	Failures    int64      `json:"failures"`
	Consecutive int64      `json:"consecutive_failures"`
	Elapsed     int64      `json:"elapsed_ms"`
	Observed    time.Time  `json:"observed_at"`
	LastSuccess *time.Time `json:"last_success_at"`
	LastFailure *time.Time `json:"last_failure_at"`
}
