package api_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"db-design-project/internal/api"
	"db-design-project/internal/db"
)

const testSecret = "unit-test-secret-key-at-least-16-chars"

func newTestRouter(s db.Store) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api.RegisterRoutes(r, s, api.RouteOptions{
		JWTSecret: testSecret,
		JWTTTL:    15 * time.Minute,
	})
	return r
}

func makeToken(t *testing.T, userID int32) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": userID,
		"exp": time.Now().Add(15 * time.Minute).Unix(),
	})
	signed, err := tok.SignedString([]byte(testSecret))
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func TestHealthAndReadiness(t *testing.T) {
	r := newTestRouter(&mockStore{})
	for _, path := range []string{"/healthz", "/health/live", "/readyz", "/health/ready"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", path, w.Code)
		}
	}

	unhealthy := newTestRouter(&mockStore{
		pingFn: func(context.Context) error { return errors.New("db down") },
	})
	w := httptest.NewRecorder()
	unhealthy.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz when DB down = %d, want 503", w.Code)
	}
}

func TestLoginSuccessAndFailure(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("strongpass123"), bcrypt.MinCost)
	r := newTestRouter(&mockStore{
		getUserByEmailFn: func(_ context.Context, email string) (db.User, error) {
			if email == "buyer@example.com" {
				return db.User{ID: 7, Email: email, PasswordHash: string(hash)}, nil
			}
			return db.User{}, sql.ErrNoRows
		},
	})

	body := bytes.NewBufferString(`{"email":"buyer@example.com","password":"strongpass123"}`)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/login", body))
	if w.Code != http.StatusOK {
		t.Fatalf("login = %d, want 200: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp["access_token"] == "" {
		t.Fatalf("expected access_token, got %s", w.Body.String())
	}

	badBody := bytes.NewBufferString(`{"email":"buyer@example.com","password":"wrongpass"}`)
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, httptest.NewRequest(http.MethodPost, "/login", badBody))
	if w2.Code != http.StatusUnauthorized {
		t.Fatalf("bad password = %d, want 401", w2.Code)
	}
}

func TestProductValidationAndErrors(t *testing.T) {
	r := newTestRouter(&mockStore{
		listAvailableProductsFn: func(context.Context, db.ListAvailableProductsParams) ([]db.Product, error) {
			return nil, errors.New("pq: internal connection string leak")
		},
	})

	// Must not leak internal DB error message
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/products", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("GET /products = %d, want 500", w.Code)
	}
	if bytes.Contains(w.Body.Bytes(), []byte("pq:")) {
		t.Fatalf("response leaked internal DB error: %s", w.Body.String())
	}

	// Invalid product ID must return 400
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/products/not-a-number", nil))
	if w2.Code != http.StatusBadRequest {
		t.Fatalf("GET /products/not-a-number = %d, want 400", w2.Code)
	}
}

func TestPlaceOrderValidationAndConflict(t *testing.T) {
	r := newTestRouter(&mockStore{
		placeOrderFn: func(_ context.Context, arg db.PlaceOrderParams) (db.OrderWithItems, error) {
			if arg.Items[0].Quantity > 5 {
				return db.OrderWithItems{}, db.ErrInsufficientStock
			}
			return db.OrderWithItems{
				Order: db.Order{ID: 42, UserID: arg.UserID, Total: sql.NullString{String: "100.00", Valid: true}},
			}, nil
		},
	})
	tok := makeToken(t, 9)

	// Empty items rejected with 400
	req := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewBufferString(`{"items":[]}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("empty items = %d, want 400", w.Code)
	}

	// Insufficient stock rejected with 409
	req2 := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewBufferString(`{"items":[{"product_id":1,"quantity":10}]}`))
	req2.Header.Set("Authorization", "Bearer "+tok)
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusConflict {
		t.Fatalf("insufficient stock = %d, want 409", w2.Code)
	}

	// Valid order succeeds with 201
	req3 := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewBufferString(`{"items":[{"product_id":1,"quantity":2}]}`))
	req3.Header.Set("Authorization", "Bearer "+tok)
	w3 := httptest.NewRecorder()
	r.ServeHTTP(w3, req3)
	if w3.Code != http.StatusCreated {
		t.Fatalf("valid order = %d, want 201: %s", w3.Code, w3.Body.String())
	}
}
