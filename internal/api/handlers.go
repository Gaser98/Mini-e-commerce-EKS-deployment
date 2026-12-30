package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/lib/pq"
	"golang.org/x/crypto/bcrypt"

	"db-design-project/internal/db"
)

type RouteOptions struct {
	JWTSecret string
	JWTTTL    time.Duration
	Logger    *slog.Logger
}

func RegisterRoutes(r *gin.Engine, store db.Store, opts RouteOptions) {
	if opts.JWTTTL <= 0 {
		opts.JWTTTL = 15 * time.Minute
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}

	// ---------- HEALTH & READINESS ----------
	liveHandler := func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	}
	readyHandler := func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := store.Ping(ctx); err != nil {
			logger.Warn("readiness_check_failed", "error", err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "not_ready"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ready"})
	}
	r.GET("/healthz", liveHandler)
	r.GET("/health/live", liveHandler)
	r.GET("/readyz", readyHandler)
	r.GET("/health/ready", readyHandler)

	// ---------- REGISTER ----------
	r.POST("/register", func(c *gin.Context) {
		var req struct {
			Email    string `json:"email"`
			FullName string `json:"full_name"`
			Password string `json:"password"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}
		req.Email = strings.ToLower(strings.TrimSpace(req.Email))
		req.FullName = strings.TrimSpace(req.FullName)
		if !strings.Contains(req.Email, "@") || len(req.Email) < 5 || len(req.Email) > 255 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "valid email is required"})
			return
		}
		if len(req.Password) < 8 || len(req.Password) > 72 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "password must be between 8 and 72 characters"})
			return
		}

		hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
		if err != nil {
			logger.Error("bcrypt_hash_failed", "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}

		user, err := store.CreateUser(c.Request.Context(), db.CreateUserParams{
			Email: req.Email,
			FullName: sql.NullString{
				String: req.FullName,
				Valid:  req.FullName != "",
			},
			PasswordHash: string(hash),
		})
		if err != nil {
			if isUniqueViolation(err) {
				c.JSON(http.StatusConflict, gin.H{"error": "email already registered"})
				return
			}
			logger.Error("create_user_failed", "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to register user"})
			return
		}

		c.JSON(http.StatusCreated, gin.H{
			"id":        user.ID,
			"email":     user.Email,
			"full_name": user.FullName.String,
		})
	})

	// ---------- LOGIN ----------
	r.POST("/login", func(c *gin.Context) {
		var req struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}
		req.Email = strings.ToLower(strings.TrimSpace(req.Email))
		if req.Email == "" || req.Password == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "email and password are required"})
			return
		}

		user, err := store.GetUserByEmail(c.Request.Context(), req.Email)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
			return
		}

		if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
			return
		}

		now := time.Now()
		token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"sub": user.ID,
			"iss": "mini-ecommerce-api",
			"iat": now.Unix(),
			"exp": now.Add(opts.JWTTTL).Unix(),
		})

		signed, err := token.SignedString([]byte(opts.JWTSecret))
		if err != nil {
			logger.Error("jwt_sign_failed", "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to issue token"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"access_token": signed,
			"token_type":   "Bearer",
			"expires_in":   int(opts.JWTTTL.Seconds()),
		})
	})

	// ---------- PUBLIC PRODUCTS ----------
	r.GET("/products", func(c *gin.Context) {
		limit := parseBoundedInt(c.Query("limit"), 20, 1, 100)
		offset := parseBoundedInt(c.Query("offset"), 0, 0, 100000)

		products, err := store.ListAvailableProducts(c.Request.Context(), db.ListAvailableProductsParams{
			Limit:  int32(limit),
			Offset: int32(offset),
		})
		if err != nil {
			logger.Error("list_products_failed", "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load products"})
			return
		}
		if products == nil {
			products = []db.Product{}
		}
		c.JSON(http.StatusOK, products)
	})

	r.GET("/products/:id", func(c *gin.Context) {
		id, err := parsePositiveID(c.Param("id"))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid product id"})
			return
		}

		product, err := store.GetProductByID(c.Request.Context(), id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error": "product not found"})
				return
			}
			logger.Error("get_product_failed", "product_id", id, "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load product"})
			return
		}
		c.JSON(http.StatusOK, product)
	})

	// ---------- AUTH GROUP ----------
	auth := r.Group("/")
	auth.Use(AuthMiddleware(opts.JWTSecret))

	auth.GET("/users/me", func(c *gin.Context) {
		uid, _ := c.Get("user_id")
		c.JSON(http.StatusOK, gin.H{"user_id": uid})
	})

	// ---------- CREATE PRODUCT ----------
	auth.POST("/products", func(c *gin.Context) {
		var req struct {
			SKU           string  `json:"sku"`
			Name          string  `json:"name"`
			Description   string  `json:"description"`
			Price         float64 `json:"price"`
			StockQuantity int32   `json:"stock_quantity"`
			Available     *bool   `json:"available"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}
		req.SKU = strings.TrimSpace(req.SKU)
		req.Name = strings.TrimSpace(req.Name)
		if req.SKU == "" || len(req.SKU) > 64 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "sku is required (max 64 chars)"})
			return
		}
		if req.Name == "" || len(req.Name) > 255 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "name is required (max 255 chars)"})
			return
		}
		if req.Price < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "price must be >= 0"})
			return
		}
		if req.StockQuantity < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "stock_quantity must be >= 0"})
			return
		}
		avail := true
		if req.Available != nil {
			avail = *req.Available
		}

		product, err := store.CreateProduct(c.Request.Context(), db.CreateProductParams{
			Sku:           req.SKU,
			Name:          req.Name,
			Description:   sql.NullString{String: req.Description, Valid: req.Description != ""},
			Price:         fmt.Sprintf("%.2f", req.Price),
			StockQuantity: req.StockQuantity,
			Available:     sql.NullBool{Bool: avail, Valid: true},
		})
		if err != nil {
			if isUniqueViolation(err) {
				c.JSON(http.StatusConflict, gin.H{"error": "product sku already exists"})
				return
			}
			logger.Error("create_product_failed", "sku", req.SKU, "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create product"})
			return
		}
		c.JSON(http.StatusCreated, product)
	})

	// ---------- PLACE ORDER (TRANSACTIONAL, CONCURRENCY-SAFE) ----------
	auth.POST("/orders", func(c *gin.Context) {
		var req struct {
			Items          []db.OrderItemInput `json:"items"`
			IdempotencyKey string              `json:"idempotency_key"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}
		if len(req.Items) == 0 || len(req.Items) > 50 {
			ordersRejectedTotal.WithLabelValues("invalid_input").Inc()
			c.JSON(http.StatusBadRequest, gin.H{"error": "items must contain between 1 and 50 entries"})
			return
		}
		for _, it := range req.Items {
			if it.ProductID <= 0 || it.Quantity <= 0 || it.Quantity > 1000 {
				ordersRejectedTotal.WithLabelValues("invalid_input").Inc()
				c.JSON(http.StatusBadRequest, gin.H{"error": "each item requires product_id > 0 and quantity between 1 and 1000"})
				return
			}
		}

		idemKey := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
		if idemKey == "" {
			idemKey = strings.TrimSpace(req.IdempotencyKey)
		}
		if len(idemKey) > 128 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "idempotency key too long (max 128 chars)"})
			return
		}

		uid := c.MustGet("user_id").(int32)
		result, err := store.PlaceOrder(c.Request.Context(), db.PlaceOrderParams{
			UserID:         uid,
			Items:          req.Items,
			IdempotencyKey: idemKey,
		})
		if err != nil {
			switch {
			case errors.Is(err, db.ErrProductNotFound):
				ordersRejectedTotal.WithLabelValues("product_not_found").Inc()
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			case errors.Is(err, db.ErrProductUnavailable):
				ordersRejectedTotal.WithLabelValues("product_unavailable").Inc()
				c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			case errors.Is(err, db.ErrInsufficientStock):
				ordersRejectedTotal.WithLabelValues("insufficient_stock").Inc()
				c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			default:
				logger.Error("place_order_failed", "user_id", uid, "error", err)
				c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to place order"})
			}
			return
		}

		ordersCreatedTotal.Inc()
		c.JSON(http.StatusCreated, result)
	})

	// ---------- LIST ORDERS ----------
	auth.GET("/orders", func(c *gin.Context) {
		uid := c.MustGet("user_id").(int32)
		orders, err := store.ListOrdersByUser(c.Request.Context(), uid)
		if err != nil {
			logger.Error("list_orders_failed", "user_id", uid, "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list orders"})
			return
		}
		if orders == nil {
			orders = []db.Order{}
		}
		c.JSON(http.StatusOK, orders)
	})

	// ---------- GET SINGLE ORDER ----------
	auth.GET("/orders/:id", func(c *gin.Context) {
		id, err := parsePositiveID(c.Param("id"))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid order id"})
			return
		}
		uid := c.MustGet("user_id").(int32)
		res, err := store.GetOrderWithItems(c.Request.Context(), uid, id)
		if err != nil {
			if errors.Is(err, db.ErrOrderNotFound) {
				c.JSON(http.StatusNotFound, gin.H{"error": "order not found"})
				return
			}
			logger.Error("get_order_failed", "order_id", id, "user_id", uid, "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load order"})
			return
		}
		c.JSON(http.StatusOK, res)
	})
}

func parsePositiveID(s string) (int32, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, errors.New("must be positive integer")
	}
	return int32(n), nil
}

func parseBoundedInt(s string, fallback, minVal, maxVal int) int {
	if s == "" {
		return fallback
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return fallback
	}
	if n < minVal {
		return minVal
	}
	if n > maxVal {
		return maxVal
	}
	return n
}

func isUniqueViolation(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == "23505"
}
