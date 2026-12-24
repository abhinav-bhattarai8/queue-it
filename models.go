package main

import (
	"encoding/json"
	"time"
)

// Workflow is the overall sequence of steps
type Workflow struct {
	ID        int64     `json:"id"`
	UserId    bool      `json:"user_id"`
	Name      string    `json:"name"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// A step can be a trigger (starts workflow) or an action step,
// config can add more options as required
type WorkflowStep struct {
	ID         int64           `json:"id"`
	WorkflowID int64           `json:"workflow_id"`
	Position   int             `json:"position"`
	Kind       string          `json:"kind"`
	NodeType   string          `json:"node_type"`
	Config     json.RawMessage `json:"config"`
	CreatedAt  time.Time       `json:"created_at"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

// A run of workflow has the following structure in DB
type WorkflowRun struct {
	ID             int64           `json:"id"`
	WorkflowID     int64           `json:"worflow_id"`
	Status         string          `json:"status"`
	Payload        json.RawMessage `json:"payload"`
	CurrentStepPos int             `json:"current_step_pos"`
	Attempts       int             `json:"attempts"`
	LastError      *string         `json:"last_error,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
	StartedAt      *time.Time      `json:"started_at,omitempty"`
	FinishedAt     *time.Time      `json:"finished_at,omitempty"`
}

// User model
type User struct {
	ID           int64     `json:"id"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
}
