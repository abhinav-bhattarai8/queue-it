package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"
)

type Worker struct {
	store *Store
	poll  time.Duration
}

func NewWorker(store *Store, poll time.Duration) *Worker {
	return &Worker{store: store, poll: poll}
}

// Set up a timer, every tick run a process
func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.poll)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.processOne(ctx)
		}
	}
}

// Do one job (one workflow)
func (w *Worker) processOne(ctx context.Context) {

	run, ok, err := w.store.ClaimNextRun(ctx)
	if err != nil {
		log.Println(err)
		return
	}
	if !ok {
		return
	}

	wf, steps, err := w.store.GetWorkflowWithSteps(ctx, run.WorkflowID)
	if err != nil {
		_ = w.store.FailRun(ctx, run.ID, err.Error())
		return
	}

	if !wf.IsActive {
		_ = w.store.FailRun(ctx, run.ID, "Workflow is inactive")
		return
	}
	payload := run.Payload

	for _, step := range steps {
		_ = w.store.SetRunStepPos(ctx, run.ID, step.Position)
		payload, err = w.executeStep(step, payload)
		if err != nil {
			_ = w.store.FailRun(ctx, run.ID, fmt.Sprintf("step %d (%s): %v", step.Position, step.NodeType, err))
			return
		}
	}

	if err := w.store.CompleteRun(ctx, run.ID); err != nil {
		log.Printf("complete run %d: %v", run.ID, err)
	}
}

// Execute one step in a workflow based on node type
func (w *Worker) executeStep(step WorkflowStep, payload json.RawMessage) (json.RawMessage, error) {
	if step.Kind == "trigger" {
		return payload, nil
	}

	switch step.NodeType {
	case "log":
		log.Printf("[run step=%d] payload=%s", step.ID, string(payload))
		return payload, nil
	case "email":
		log.Printf("[run step=%d] email stub config=%s payload=%s", step.ID, string(step.Config), string(payload))
		return payload, nil
	default:
		return nil, fmt.Errorf("unknown node_type %q", step.NodeType)
	}
}
