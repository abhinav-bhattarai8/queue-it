// Backend uses stateful, session-based authentication with http only cookies

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// key name and session duration
const (
	sessionCookieName = "session_token"
	sessionDuration   = 7 * 24 * time.Hour
)

type contextKey string

const userContextKey contextKey = "authUser"

// Hash password using bcrypt
func hashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}

// Compare password against hash
func checkPassword(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

// Generate raw token and hash it
func generateSessionToken() (rawToken string, tokenHash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}

	// convert raw binary bytes into a safe ASCII string that fits in a cookie
	rawToken = base64.RawURLEncoding.EncodeToString(b)
	tokenHash = hashToken(rawToken)
	return rawToken, tokenHash, nil
}

// Helper function to hash raw tokens
func hashToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

// Create the session cookie
func setSessionCookie(w http.ResponseWriter, rawToken string, expiresAt time.Time, isProd bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    rawToken,
		Path:     "/", // browser sends cookie to every path on domain
		Expires:  expiresAt,
		HttpOnly: true,
		Secure:   isProd,
		SameSite: http.SameSiteLaxMode, // stop browser from sending cookie on cross-site requests
	})
}

// Clear a cookie by overwriting
func clearSessionCookie(w http.ResponseWriter, isProd bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isProd,
		SameSite: http.SameSiteLaxMode,
	})
}

// Return user if present
func userFromContext(ctx context.Context) (*User, bool) {
	// pull value stored in userContextKey and type-assert it to *User
	u, ok := ctx.Value(userContextKey).(*User)
	return u, ok
}

// Main auth
// Take an http handler function and return a new handler function
func (s *Store) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil || cookie.Value == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		tokenHash := hashToken(cookie.Value)
		user, err := s.GetUserBySessionTokenHash(r.Context(), tokenHash)

		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		ctx := context.WithValue(r.Context(), userContextKey, user)
		next(w, r.WithContext(ctx))
	}
}
