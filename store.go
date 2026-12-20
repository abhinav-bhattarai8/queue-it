package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Insert a new workflow into the database and return Workflow struct if successful
func (s *Store) CreateWorkflow(ctx context.Context, name string) (Workflow, error) {

	const query = `INSERT INTO workflows (name) VALUES ($1) RETURNING id, name, is_active, created_at, updated_at;`

	var wf Workflow
	err := s.pool.QueryRow(ctx, query, name).Scan(&wf.ID, &wf.Name, &wf.IsActive, &wf.CreatedAt, &wf.UpdatedAt)

	if err != nil {
		return Workflow{}, fmt.Errorf("create workflow: %w", err)
	}

	return wf, nil
}

// Add a step into an exisiting workflow and return WorkflowStep struct if successful
func (s *Store) AddStep(ctx context.Context, workflowID int64,
	position int, kind string, node_type string,
	config json.RawMessage) (WorkflowStep, error) {

	if len(config) == 0 {
		config = json.RawMessage(`{}`)
	}

	const query = `INSERT INTO workflow_steps (workflow_id, position, kind, 
	node_type, config) VALUES ($1, $2, $3, $4, $5) RETURNING id, 
	workflow_id, position, kind, node_type, config, created_at, updated_at
	;`
	var wfs WorkflowStep

	err := s.pool.QueryRow(ctx, query, workflowID, position, kind, node_type, config).Scan(&wfs.ID, &wfs.WorkflowID, &wfs.Position, &wfs.Kind,
		&wfs.NodeType, &wfs.Config, &wfs.CreatedAt, &wfs.UpdatedAt)

	if err != nil {
		return WorkflowStep{}, fmt.Errorf("add step: %w", err)
	}

	return wfs, nil
}

// Get Workflow and all steps in the workflow from Workflow ID
func (s *Store) GetWorkflowWithSteps(ctx context.Context, workflowID int64) (Workflow, []WorkflowStep, error) {

	// first fetch workflow based on id, then all associated steps by matching the same id
	const fetchWorkflow = `SELECT id, name, is_active, created_at, updated_at FROM workflows WHERE id=$1 ;`
	const fetchSteps = `SELECT id, workflow_id, position, kind, node_type, config, created_at, 
	updated_at FROM workflow_steps WHERE workflow_id =$1 ORDER BY position ASC ;`

	var wf Workflow

	err := s.pool.QueryRow(ctx, fetchWorkflow, workflowID).Scan(&wf.ID, &wf.Name,
		&wf.IsActive, &wf.CreatedAt, &wf.UpdatedAt)

	if errors.Is(err, pgx.ErrNoRows) {
		return Workflow{}, nil, nil
	}

	if err != nil {
		return Workflow{}, nil, fmt.Errorf("get workflow with steps, query row workflow: %w", err)
	}

	rows, err := s.pool.Query(ctx, fetchSteps, workflowID)

	if err != nil {
		return Workflow{}, nil, fmt.Errorf("get workflow with steps, query steps: %w", err)
	}
	defer rows.Close()

	// convert pgx rows into a list of workflow steps
	steps, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (WorkflowStep, error) {
		var step WorkflowStep

		err := row.Scan(
			&step.ID, &step.WorkflowID, &step.Position, &step.Kind,
			&step.NodeType, &step.Config, &step.CreatedAt, &step.UpdatedAt,
		)

		return step, err
	})

	if err != nil {
		return Workflow{}, nil, fmt.Errorf("get workflow with steps, scan step: %w", err)
	}

	return wf, steps, nil
}

// Insert a workflow run in the database
func (s *Store) CreateRun(ctx context.Context, workflowID int64, payload json.RawMessage) (WorkflowRun, error) {

	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}

	const query = `INSERT INTO workflow_runs (workflow_id, status, payload)
	  VALUES ($1, $2, $3) RETURNING id, workflow_id, status, payload, current_step_pos,
	  attempts, last_error, created_at, started_at, finished_at;
	`

	var run WorkflowRun
	err := s.pool.QueryRow(ctx, query, workflowID, "queued", payload).Scan(
		&run.ID, &run.WorkflowID, &run.Status, &run.Payload,
		&run.CurrentStepPos, &run.Attempts, &run.LastError,
		&run.CreatedAt, &run.StartedAt, &run.FinishedAt,
	)

	if err != nil {
		return WorkflowRun{}, fmt.Errorf("create run: %w", err)
	}

	return run, nil
}

// Pick a queued run
func (s *Store) ClaimNextRun(ctx context.Context) (WorkflowRun, bool, error) {

	const query = `
	   WITH next_run AS (
	      SELECT id
		  FROM workflow_runs
		  WHERE status = 'queued'
		  ORDER BY id ASC
		  FOR UPDATE SKIP LOCKED
		  LIMIT 1
	   )
	   UPDATE workflow_runs wr 
	   SET status = 'running',
	       attempts = wr.attempts + 1,
		   started_at = COALESCE(wr.started_at, NOW())
		FROM next_run 
		WHERE wr.id = next_run.id
		RETURNING wr.id, wr.workflow_id, wr.status, wr.payload, wr.current_step_pos,
		          wr.attempts, wr.last_error, wr.created_at, wr.started_at, wr.finished_at

	;`

	var run WorkflowRun
	err := s.pool.QueryRow(ctx, query).Scan(
		&run.ID, &run.WorkflowID, &run.Status, &run.Payload,
		&run.CurrentStepPos, &run.Attempts, &run.LastError,
		&run.CreatedAt, &run.StartedAt, &run.FinishedAt,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return WorkflowRun{}, false, nil
	}
	if err != nil {
		return WorkflowRun{}, false, fmt.Errorf("claim next run: %w", err)
	}
	return run, true, nil
}

// Set what step the workflow is currently on
func (s *Store) SetRunStepPos(ctx context.Context, runID int64, pos int) error {
	const query = `UPDATE workflow_runs SET current_step_pos = $2 WHERE id = $1;`

	_, err := s.pool.Exec(ctx, query, runID, pos)
	return err
}

// Update status of a run as complete
func (s *Store) CompleteRun(ctx context.Context, runID int64) error {
	const query = `UPDATE workflow_runs SET status = 'succeeded', finished_at = NOW(), 
	last_error =NULL WHERE id = $1;`

	_, err := s.pool.Exec(ctx, query, runID)
	return err
}

// Update status of a run as failed
func (s *Store) FailRun(ctx context.Context, runID int64, errMsg string) error {
	const query = `
		UPDATE workflow_runs
		SET status = 'failed', finished_at = NOW(), last_error = $2
		WHERE id = $1
	`
	_, err := s.pool.Exec(ctx, query, runID, errMsg)
	return err
}

func (s *Store) UpdateRunPayload(ctx context.Context, runID int64, payload json.RawMessage) error {
	const query = `UPDATE workflow_runs SET payload = $2 WHERE id = $1;`
	_, err := s.pool.Exec(ctx, query, runID, payload)
	return err
}
