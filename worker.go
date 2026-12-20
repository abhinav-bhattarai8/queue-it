package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"
)

type Worker struct {
	store       *Store
	emailSender EmailSender
	poll        time.Duration
	httpClient  *http.Client
}

func NewWorker(store *Store, emailSender EmailSender, poll time.Duration) *Worker {
	return &Worker{store: store, emailSender: emailSender, poll: poll, httpClient: &http.Client{Timeout: 10 * time.Second}}
}

// Set up a timer, every tick runs a process
func (w *Worker) Run(ctx context.Context) {
	log.Printf("worker loop started (pool=%s)", w.poll)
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
		w.failRun(ctx, run.ID, err.Error())
		return
	}

	if !wf.IsActive {
		w.failRun(ctx, run.ID, "Workflow is inactive")
		return
	}
	payload := run.Payload

	for _, step := range steps {
		if err := w.store.SetRunStepPos(ctx, run.ID, step.Position); err != nil {
			log.Printf("[run id=%d] set step pos %d: %v", run.ID, step.Position, err)
		}
		stepCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		payload, err = w.executeStep(stepCtx, step, payload)
		cancel()

		if err != nil {
			errMsg := fmt.Sprintf("step %d (%s): %v", step.Position, step.NodeType, err)
			log.Printf("[run id=%d] %s", run.ID, errMsg)
			w.failRun(ctx, run.ID, errMsg)
			return
		}

		if err := w.store.UpdateRunPayload(ctx, run.ID, payload); err != nil {
			log.Printf("[run id=%d] update payload at step %d: %v", run.ID, step.Position, err)
		}
	}

	completeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	if err := w.store.CompleteRun(completeCtx, run.ID); err != nil {
		log.Printf("complete run %d: %v", run.ID, err)
		return
	}
	log.Printf("[run id=%d workflow=%d] succeeded", run.ID, run.WorkflowID)
}

func (w *Worker) failRun(parentCtx context.Context, runID int64, errMsg string) {
	failCtx, cancel := context.WithTimeout(context.WithoutCancel(parentCtx), 5*time.Second)
	defer cancel()

	if err := w.store.FailRun(failCtx, runID, errMsg); err != nil {
		log.Printf("fail run %d: %v (original error: %s)", runID, err, errMsg)
	}

}

// Execute one step in a workflow based on node type
func (w *Worker) executeStep(ctx context.Context, step WorkflowStep, payload json.RawMessage) (json.RawMessage, error) {
	if step.Kind == "trigger" {
		return payload, nil
	}

	switch step.NodeType {
	case "email":

		if w.emailSender == nil {
			return nil, fmt.Errorf("email sender is not configured")
		}
		msg, err := renderEmail(step.Config, payload)
		if err != nil {
			return nil, err
		}
		if err := w.emailSender.Send(ctx, msg); err != nil {
			return nil, fmt.Errorf("send email: %w", err)
		}
		log.Printf("[run step=%d] email sent to=%s subject=%q", step.ID, msg.To, msg.Subject)
		return payload, nil

	case "http":
		updated, err := executeHTTP(ctx, w.httpClient, step.Config, payload)
		if err == nil {
			log.Printf("[run step=%d] http completed", step.ID)
		}
		return updated, err

	default:
		return nil, fmt.Errorf("unknown node_type %q", step.NodeType)
	}
}
