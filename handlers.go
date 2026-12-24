package main

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
)

type API struct {
	store  *Store
	isProd bool
}

// Helper function to encode data and messages to an http response as json
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Helper function to encode error messages to an http response as json
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// Helper function to convert path value to an integer (int64), sends error over http if unsuccessful or bad request
func parseID(w http.ResponseWriter, r *http.Request, key string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(key), 10, 64)

	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid "+key)
		return 0, false
	}
	return id, true
}

// All API routes
func (a *API) routes() *http.ServeMux {
	mux := http.NewServeMux()

	// health check and workflow trigger with webhook
	mux.HandleFunc("GET /healthz", a.healthz)
	mux.HandleFunc("POST /webhooks/{id}", a.triggerWebhook)

	// all user authentication
	mux.HandleFunc("POST /auth/register", a.register)
	mux.HandleFunc("POST /auth/login", a.login)
	mux.HandleFunc("POST /auth/logout", a.logout)
	mux.HandleFunc("GET /auth/me", a.store.requireAuth(a.me))

	// workflows and steps
	mux.HandleFunc("POST /workflows", a.store.requireAuth(a.createWorkflow))
	mux.HandleFunc("GET /workflows", a.store.requireAuth(a.listWorkflows))
	mux.HandleFunc("POST /workflows/{id}/steps", a.store.requireAuth(a.addStep))
	mux.HandleFunc("GET /workflows/{id}", a.store.requireAuth(a.getWorkflowWithSteps))

	return mux
}

// Do a health checkup
func (a *API) healthz(w http.ResponseWriter, r *http.Request) {
	if err := a.store.pool.Ping(r.Context()); err != nil {
		log.Printf("healthz ping: %v", err)
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// Create a workflow based on name sent through request
func (a *API) createWorkflow(w http.ResponseWriter, r *http.Request) {
	user, _ := userFromContext(r.Context())
	var req struct {
		Name string `json:"name"`
	}

	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil || req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
	}

	wf, err := a.store.CreateWorkflow(r.Context(), user.ID, req.Name)
	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "could not create workflow")
		return
	}

	writeJSON(w, http.StatusCreated, wf)
}

// Add a step to a workflow based on struct send through request
func (a *API) addStep(w http.ResponseWriter, r *http.Request) {
	user, _ := userFromContext(r.Context())
	wfID, ok := parseID(w, r, "id")

	if !ok {
		return
	}

	wf, _, err := a.store.GetWorkflowStepsByUser(r.Context(), wfID, user.ID)

	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "could not verify workflow")
		return
	}

	if wf.ID == 0 {
		writeError(w, http.StatusNotFound, "workflow not found")
		return
	}

	var req struct {
		Position int             `json:"position"`
		Kind     string          `json:"kind"`
		NodeType string          `json:"node_type"`
		Config   json.RawMessage `json:"config"`
	}

	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	wfs, err := a.store.AddStep(r.Context(), wfID, req.Position, req.Kind, req.NodeType, req.Config)

	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "could not add step")
		return
	}

	writeJSON(w, http.StatusCreated, wfs)
}

// Fetch workflow and its steps based on Workflow ID in path value in request
func (a *API) getWorkflowWithSteps(w http.ResponseWriter, r *http.Request) {
	user, _ := userFromContext(r.Context())
	wfID, ok := parseID(w, r, "id")

	if !ok {
		return
	}

	type res struct {
		Workflow Workflow       `json:"workflow"`
		Steps    []WorkflowStep `json:"steps"`
	}

	wf, wfs, err := a.store.GetWorkflowStepsByUser(r.Context(), wfID, user.ID)

	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "could not fetch workflow")
		return
	}

	if wf.ID == 0 {
		writeError(w, http.StatusNotFound, "workflow not found")
	}

	writeJSON(w, http.StatusOK, res{Workflow: wf, Steps: wfs})

}

func (a *API) triggerWebhook(w http.ResponseWriter, r *http.Request) {
	wfID, ok := parseID(w, r, "id")

	if !ok {
		return
	}

	wf, steps, err := a.store.GetWorkflowWithSteps(r.Context(), wfID)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "workflow not found")
			return
		}
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "could not load workflow")
		return
	}
	if !wf.IsActive {
		writeError(w, http.StatusConflict, "workflow is inactive")
		return
	}
	hasWebhook := false
	for _, s := range steps {
		if s.Kind == "trigger" && s.NodeType == "webhook" {
			hasWebhook = true
			break
		}
	}
	if !hasWebhook {
		writeError(w, http.StatusBadRequest, "workflow has no webhook trigger")
		return
	}

	var payload json.RawMessage
	defer r.Body.Close()

	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid JSON payload")
			return
		}
	}
	run, err := a.store.CreateRun(r.Context(), wfID, payload)
	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "could not enqueue run")
		return
	}
	writeJSON(w, http.StatusAccepted, run)

}

// Return all workflows for a user
func (a *API) listWorkflows(w http.ResponseWriter, r *http.Request) {
	user, _ := userFromContext(r.Context())
	workflows, err := a.store.GetWorkflowsByUser(r.Context(), user.ID)
	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "could not list workflows for user")
		return
	}
	writeJSON(w, http.StatusOK, workflows)
}
