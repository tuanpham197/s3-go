package middleware

import (
	"context"
	"net/http"
	"strings"
	"sync"

	"github.com/golang-jwt/jwt/v5"
)

type contextKey string

const (
	UserIDKey contextKey = "userID"
	JTIKey    contextKey = "jti"
)

// Denylist is a thread-safe in-memory set of revoked JWT IDs.
type Denylist struct {
	mu  sync.RWMutex
	ids map[string]struct{}
}

func NewDenylist() *Denylist {
	return &Denylist{ids: make(map[string]struct{})}
}

func (d *Denylist) Add(jti string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ids[jti] = struct{}{}
}

func (d *Denylist) Contains(jti string) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	_, ok := d.ids[jti]
	return ok
}

// RequireAuth returns a middleware that validates JWT from Authorization header.
func RequireAuth(secret string, deny *Denylist) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if !strings.HasPrefix(authHeader, "Bearer ") {
				http.Error(w, `{"error":"Unauthenticated"}`, http.StatusUnauthorized)
				return
			}
			tokenStr := strings.TrimPrefix(authHeader, "Bearer ")

			token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) {
				if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
					return nil, jwt.ErrSignatureInvalid
				}
				return []byte(secret), nil
			})
			if err != nil || !token.Valid {
				http.Error(w, `{"error":"Unauthenticated"}`, http.StatusUnauthorized)
				return
			}

			claims, ok := token.Claims.(jwt.MapClaims)
			if !ok {
				http.Error(w, `{"error":"Unauthenticated"}`, http.StatusUnauthorized)
				return
			}

			jti, _ := claims["jti"].(string)
			if jti == "" {
				// Tokens without a jti cannot be tracked in the denylist — reject them.
				http.Error(w, `{"error":"Unauthenticated"}`, http.StatusUnauthorized)
				return
			}
			if deny.Contains(jti) {
				http.Error(w, `{"error":"Unauthenticated"}`, http.StatusUnauthorized)
				return
			}

			sub, _ := claims["sub"].(string)
			ctx := context.WithValue(r.Context(), UserIDKey, sub)
			ctx = context.WithValue(ctx, JTIKey, jti)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// CORS adds permissive CORS headers for the configured origin.
func CORS(origin string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
