package handler_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/org/s3-video-manager/config"
	"github.com/org/s3-video-manager/internal/handler"
	"github.com/org/s3-video-manager/internal/middleware"
)

func authRouter(cfg config.Config) http.Handler {
	r := chi.NewRouter()
	ah := handler.NewAuthHandler(cfg)

	r.Post("/api/auth/login", ah.Login)
	r.Group(func(r chi.Router) {
		r.Use(middleware.RequireAuth(cfg.JWTSecret, ah.Denylist()))
		r.Get("/api/auth/session", ah.Session)
		r.Post("/api/auth/logout", ah.Logout)
	})
	return r
}

func TestLogin_ValidCredentials(t *testing.T) {
	cfg := config.Config{
		JWTSecret:     "test-secret",
		AdminEmail:    "admin@example.com",
		AdminPassword: "pass",
	}
	body, _ := json.Marshal(map[string]string{"email": "admin@example.com", "password": "pass"})
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	authRouter(cfg).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	json.NewDecoder(rec.Body).Decode(&resp)
	if resp["sessionToken"] == "" || resp["sessionToken"] == nil {
		t.Fatal("expected sessionToken in response")
	}
}

func TestLogin_InvalidCredentials(t *testing.T) {
	cfg := config.Config{JWTSecret: "s", AdminEmail: "a@b.com", AdminPassword: "right"}
	body, _ := json.Marshal(map[string]string{"email": "a@b.com", "password": "wrong"})
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	authRouter(cfg).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestSession_WithoutToken(t *testing.T) {
	cfg := config.Config{JWTSecret: "s", AdminEmail: "a@b.com", AdminPassword: "p"}
	req := httptest.NewRequest(http.MethodGet, "/api/auth/session", nil)
	rec := httptest.NewRecorder()
	authRouter(cfg).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestRequireAuth_TokenWithoutJTI_IsRejected(t *testing.T) {
	// Craft a validly-signed token that deliberately omits the jti claim.
	// The middleware must reject it with 401 rather than silently allowing it.
	const secret = "test-secret"
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "u_01",
		// intentionally no "jti"
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	signed, err := token.SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}

	cfg := config.Config{JWTSecret: secret, AdminEmail: "a@b.com", AdminPassword: "p"}
	req := httptest.NewRequest(http.MethodGet, "/api/auth/session", nil)
	req.Header.Set("Authorization", "Bearer "+signed)
	rec := httptest.NewRecorder()
	authRouter(cfg).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for token without jti, got %d", rec.Code)
	}
}

func TestLogout_ThenSessionReturns401(t *testing.T) {
	cfg := config.Config{JWTSecret: "test-secret", AdminEmail: "a@b.com", AdminPassword: "p"}
	router := authRouter(cfg)

	// 1. Login
	body, _ := json.Marshal(map[string]string{"email": "a@b.com", "password": "p"})
	loginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != 200 {
		t.Fatalf("login failed: %d", loginRec.Code)
	}
	var loginResp map[string]interface{}
	json.NewDecoder(loginRec.Body).Decode(&loginResp)
	token := loginResp["sessionToken"].(string)

	// 2. Logout
	logoutReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	logoutReq.Header.Set("Authorization", "Bearer "+token)
	logoutRec := httptest.NewRecorder()
	router.ServeHTTP(logoutRec, logoutReq)
	if logoutRec.Code != http.StatusNoContent {
		t.Fatalf("logout expected 204, got %d", logoutRec.Code)
	}

	// 3. Session should now be 401
	sessReq := httptest.NewRequest(http.MethodGet, "/api/auth/session", nil)
	sessReq.Header.Set("Authorization", "Bearer "+token)
	sessRec := httptest.NewRecorder()
	router.ServeHTTP(sessRec, sessReq)
	if sessRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", sessRec.Code)
	}
}
