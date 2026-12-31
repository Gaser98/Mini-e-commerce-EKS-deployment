//go:build integration

package api_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"

	"db-design-project/internal/api"
	"db-design-project/internal/db"
)

func openIntegrationDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("TEST_DATABASE_URL must be set for integration tests")
	}
	conn, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	conn.SetMaxOpenConns(20)
	if err := conn.Ping(); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if err := db.RunMigrations(context.Background(), conn); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func TestIntegrationOrderFlowAndConcurrencyNoOversell(t *testing.T) {
	conn := openIntegrationDB(t)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		secret = "test-only-jwt-value"
	}
	api.RegisterRoutes(r, db.NewStore(conn), api.RouteOptions{
		JWTSecret: secret,
		JWTTTL:    15 * time.Minute,
	})

	// 1. Register & login a unique user
	email := fmt.Sprintf("buyer-%d@example.com", time.Now().UnixNano())
	regBody := fmt.Sprintf(`{"email":%q,"full_name":"Test Buyer","password":"SecurePass123!"}`, email)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/register", bytes.NewBufferString(regBody)))
	if w.Code != http.StatusCreated {
		t.Fatalf("register = %d: %s", w.Code, w.Body.String())
	}

	loginBody := fmt.Sprintf(`{"email":%q,"password":"SecurePass123!"}`, email)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/login", bytes.NewBufferString(loginBody)))
	if w.Code != http.StatusOK {
		t.Fatalf("login = %d: %s", w.Code, w.Body.String())
	}
	var loginResp struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &loginResp); err != nil || loginResp.AccessToken == "" {
		t.Fatalf("decode login response: %v", err)
	}

	// 2. Create product with stock_quantity = 3
	sku := fmt.Sprintf("SKU-CONC-%d", time.Now().UnixNano())
	prodBody := fmt.Sprintf(`{"sku":%q,"name":"Limited GPU","price":499.99,"stock_quantity":3}`, sku)
	req := httptest.NewRequest(http.MethodPost, "/products", bytes.NewBufferString(prodBody))
	req.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("create product = %d: %s", w.Code, w.Body.String())
	}
	var created db.Product
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode product: %v", err)
	}

	// 3. Fire 10 concurrent order requests of quantity 1 each against stock=3
	const workers = 10
	var succeeded atomic.Int32
	var conflicted atomic.Int32
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			orderBody := fmt.Sprintf(`{"items":[{"product_id":%d,"quantity":1}]}`, created.ID)
			oreq := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewBufferString(orderBody))
			oreq.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
			ow := httptest.NewRecorder()
			r.ServeHTTP(ow, oreq)
			switch ow.Code {
			case http.StatusCreated:
				succeeded.Add(1)
			case http.StatusConflict:
				conflicted.Add(1)
			default:
				t.Errorf("unexpected status %d: %s", ow.Code, ow.Body.String())
			}
		}()
	}
	wg.Wait()

	if succeeded.Load() != 3 || conflicted.Load() != 7 {
		t.Fatalf("expected 3 created and 7 conflicts, got created=%d conflict=%d", succeeded.Load(), conflicted.Load())
	}

	// 4. Verify final stock is exactly 0
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/products/%d", created.ID), nil))
	if w.Code != http.StatusOK {
		t.Fatalf("get product = %d", w.Code)
	}
	var after db.Product
	_ = json.Unmarshal(w.Body.Bytes(), &after)
	if after.StockQuantity != 0 {
		t.Fatalf("expected final stock_quantity=0, got %d", after.StockQuantity)
	}
}
