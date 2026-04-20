package handler

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/org/s3-video-manager/config"
	"github.com/org/s3-video-manager/internal/middleware"
)

// AuthHandler handles login, logout and session endpoints.
type AuthHandler struct {
	cfg     config.Config
	denylist *middleware.Denylist
}

func NewAuthHandler(cfg config.Config) *AuthHandler {
	return &AuthHandler{cfg: cfg, denylist: middleware.NewDenylist()}
}

// Denylist exposes the denylist so it can be passed to RequireAuth middleware.
func (h *AuthHandler) Denylist() *middleware.Denylist {
	return h.denylist
}

// Login authenticates with email/password and returns a JWT.
//
// POST /api/auth/login
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}

	if req.Email != h.cfg.AdminEmail || req.Password != h.cfg.AdminPassword {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Invalid credentials"})
		return
	}

	jti := uuid.NewString()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "u_01",
		"jti": jti,
		"exp": time.Now().Add(24 * time.Hour).Unix(),
	})
	signed, err := token.SignedString([]byte(h.cfg.JWTSecret))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "token error"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"user":         map[string]string{"id": "u_01", "email": req.Email},
		"sessionToken": signed,
	})
}

// Logout adds the token's jti to the denylist.
// The jti is read from the request context set by RequireAuth middleware —
// no re-parsing needed since the token was already validated.
//
// POST /api/auth/logout
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if jti, _ := r.Context().Value(middleware.JTIKey).(string); jti != "" {
		h.denylist.Add(jti)
	}
	w.WriteHeader(http.StatusNoContent)
}

// Session returns the currently authenticated user.
//
// GET /api/auth/session
func (h *AuthHandler) Session(w http.ResponseWriter, r *http.Request) {
	userID, _ := r.Context().Value(middleware.UserIDKey).(string)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"user": map[string]string{"id": userID, "email": h.cfg.AdminEmail},
	})
}
