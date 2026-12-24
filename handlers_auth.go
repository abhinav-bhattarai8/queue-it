package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// Create user and start session
func (a *API) register(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	// Password and email criteria
	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	if req.Email == "" || len(req.Password) < 8 {
		writeError(w, http.StatusBadRequest, "email required and password must be at least 8 chars")
	}

	hash, err := hashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not hash password")
		return
	}

	// DB operation
	user, err := a.store.CreateUser(r.Context(), req.Email, hash)
	if err != nil {
		writeError(w, http.StatusConflict, "could not create user")
		return
	}

	// create a session
	rawToken, tokenHash, err := generateSessionToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create session")
		return
	}
	expiresAt := time.Now().Add(sessionDuration)
	if err := a.store.CreateSession(r.Context(), user.ID, tokenHash, expiresAt); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save session")
		return
	}

	setSessionCookie(w, rawToken, expiresAt, a.isProd)
	writeJSON(w, http.StatusCreated, user)
}

// Verify credentials and start session
func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	// verification
	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	user, err := a.store.GetUserByEmail(r.Context(), req.Email)
	if err != nil || !checkPassword(req.Password, user.PasswordHash) {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}

	// create session
	rawToken, tokenHash, err := generateSessionToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create session")
		return
	}

	expiresAt := time.Now().Add(sessionDuration)
	if err := a.store.CreateSession(r.Context(), user.ID, tokenHash, expiresAt); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save session")
		return
	}

	setSessionCookie(w, rawToken, expiresAt, a.isProd)
	writeJSON(w, http.StatusOK, user)
}

// Kill session in DB and clear cookie
func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
		_ = a.store.DeleteSession(r.Context(), hashToken(cookie.Value))
	}
	clearSessionCookie(w, a.isProd)
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged out"})
}

// Return current logged in user
func (a *API) me(w http.ResponseWriter, r *http.Request) {
	user, _ := userFromContext(r.Context())
	writeJSON(w, http.StatusOK, user)
}
