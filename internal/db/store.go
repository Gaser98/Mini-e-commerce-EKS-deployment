package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

var (
	ErrProductNotFound    = errors.New("product not found")
	ErrProductUnavailable = errors.New("product unavailable")
	ErrInsufficientStock  = errors.New("insufficient stock")
	ErrOrderNotFound      = errors.New("order not found")
)

type OrderItemInput struct {
	ProductID int32 `json:"product_id"`
	Quantity  int32 `json:"quantity"`
}

type PlaceOrderParams struct {
	UserID         int32
	Items          []OrderItemInput
	IdempotencyKey string
}

type OrderWithItems struct {
	Order Order       `json:"order"`
	Items []OrderItem `json:"items"`
}

// Store extends Querier with health checks and transactional operations.
type Store interface {
	Querier
	Ping(ctx context.Context) error
	PlaceOrder(ctx context.Context, arg PlaceOrderParams) (OrderWithItems, error)
	GetOrderWithItems(ctx context.Context, userID, orderID int32) (OrderWithItems, error)
}

type SQLStore struct {
	*Queries
	conn *sql.DB
}

func NewStore(conn *sql.DB) *SQLStore {
	return &SQLStore{
		Queries: New(conn),
		conn:    conn,
	}
}

func (s *SQLStore) Ping(ctx context.Context) error {
	return s.conn.PingContext(ctx)
}

// PlaceOrder atomically validates stock, decrements inventory using row-level
// locks (SELECT ... FOR UPDATE ordered by product ID to prevent deadlocks),
// computes the order total server-side, and inserts the order and its items.
func (s *SQLStore) PlaceOrder(ctx context.Context, arg PlaceOrderParams) (OrderWithItems, error) {
	if len(arg.Items) == 0 {
		return OrderWithItems{}, errors.New("order must contain at least one item")
	}

	// Merge duplicate product IDs and sort ascending to prevent lock-order deadlocks.
	qtyByProduct := make(map[int32]int32, len(arg.Items))
	for _, it := range arg.Items {
		if it.ProductID <= 0 || it.Quantity <= 0 {
			return OrderWithItems{}, errors.New("invalid product_id or quantity")
		}
		qtyByProduct[it.ProductID] += it.Quantity
	}
	productIDs := make([]int32, 0, len(qtyByProduct))
	for pid := range qtyByProduct {
		productIDs = append(productIDs, pid)
	}
	sort.Slice(productIDs, func(i, j int) bool { return productIDs[i] < productIDs[j] })

	tx, err := s.conn.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return OrderWithItems{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	// Idempotency check if caller provided a key.
	if arg.IdempotencyKey != "" {
		existing, found, err := findOrderByIdempotency(ctx, tx, arg.UserID, arg.IdempotencyKey)
		if err != nil {
			return OrderWithItems{}, err
		}
		if found {
			return existing, nil
		}
	}

	type lockedItem struct {
		productID int32
		quantity  int32
		unitPrice string
		cents     int64
	}
	locked := make([]lockedItem, 0, len(productIDs))
	var totalCents int64

	for _, pid := range productIDs {
		qty := qtyByProduct[pid]
		var priceStr string
		var stock int32
		var available bool

		err := tx.QueryRowContext(ctx,
			`SELECT price, stock_quantity, available FROM products WHERE id = $1 FOR UPDATE`,
			pid,
		).Scan(&priceStr, &stock, &available)
		if errors.Is(err, sql.ErrNoRows) {
			return OrderWithItems{}, fmt.Errorf("%w: id=%d", ErrProductNotFound, pid)
		}
		if err != nil {
			return OrderWithItems{}, fmt.Errorf("lock product %d: %w", pid, err)
		}
		if !available {
			return OrderWithItems{}, fmt.Errorf("%w: id=%d", ErrProductUnavailable, pid)
		}
		if stock < qty {
			return OrderWithItems{}, fmt.Errorf("%w: product_id=%d requested=%d available=%d", ErrInsufficientStock, pid, qty, stock)
		}

		unitCents, err := parsePriceToCents(priceStr)
		if err != nil {
			return OrderWithItems{}, fmt.Errorf("parse price for product %d: %w", pid, err)
		}

		if _, err := tx.ExecContext(ctx,
			`UPDATE products SET stock_quantity = stock_quantity - $2, updated_at = now() WHERE id = $1`,
			pid, qty,
		); err != nil {
			return OrderWithItems{}, fmt.Errorf("decrement stock for product %d: %w", pid, err)
		}

		totalCents += unitCents * int64(qty)
		locked = append(locked, lockedItem{
			productID: pid,
			quantity:  qty,
			unitPrice: priceStr,
			cents:     unitCents,
		})
	}

	totalStr := formatCents(totalCents)
	var idemVal sql.NullString
	if arg.IdempotencyKey != "" {
		idemVal = sql.NullString{String: arg.IdempotencyKey, Valid: true}
	}

	var order Order
	err = tx.QueryRowContext(ctx,
		`INSERT INTO orders (user_id, status, total, idempotency_key) VALUES ($1, 'confirmed', $2, $3) RETURNING id, user_id, status, total, idempotency_key, created_at`,
		arg.UserID, totalStr, idemVal,
	).Scan(&order.ID, &order.UserID, &order.Status, &order.Total, &order.IdempotencyKey, &order.CreatedAt)
	if err != nil {
		return OrderWithItems{}, fmt.Errorf("insert order: %w", err)
	}

	items := make([]OrderItem, 0, len(locked))
	for _, li := range locked {
		var oi OrderItem
		err := tx.QueryRowContext(ctx,
			`INSERT INTO order_items (order_id, product_id, quantity, unit_price) VALUES ($1, $2, $3, $4) RETURNING id, order_id, product_id, quantity, unit_price`,
			order.ID, li.productID, li.quantity, li.unitPrice,
		).Scan(&oi.ID, &oi.OrderID, &oi.ProductID, &oi.Quantity, &oi.UnitPrice)
		if err != nil {
			return OrderWithItems{}, fmt.Errorf("insert order item: %w", err)
		}
		items = append(items, oi)
	}

	if err := tx.Commit(); err != nil {
		return OrderWithItems{}, fmt.Errorf("commit order tx: %w", err)
	}

	return OrderWithItems{Order: order, Items: items}, nil
}

func (s *SQLStore) GetOrderWithItems(ctx context.Context, userID, orderID int32) (OrderWithItems, error) {
	var order Order
	err := s.conn.QueryRowContext(ctx,
		`SELECT id, user_id, status, total, idempotency_key, created_at FROM orders WHERE id = $1 AND user_id = $2`,
		orderID, userID,
	).Scan(&order.ID, &order.UserID, &order.Status, &order.Total, &order.IdempotencyKey, &order.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return OrderWithItems{}, ErrOrderNotFound
	}
	if err != nil {
		return OrderWithItems{}, err
	}

	rows, err := s.conn.QueryContext(ctx,
		`SELECT id, order_id, product_id, quantity, unit_price FROM order_items WHERE order_id = $1 ORDER BY id`,
		order.ID,
	)
	if err != nil {
		return OrderWithItems{}, err
	}
	defer rows.Close()

	items := make([]OrderItem, 0)
	for rows.Next() {
		var oi OrderItem
		if err := rows.Scan(&oi.ID, &oi.OrderID, &oi.ProductID, &oi.Quantity, &oi.UnitPrice); err != nil {
			return OrderWithItems{}, err
		}
		items = append(items, oi)
	}
	if err := rows.Err(); err != nil {
		return OrderWithItems{}, err
	}
	return OrderWithItems{Order: order, Items: items}, nil
}

func findOrderByIdempotency(ctx context.Context, tx *sql.Tx, userID int32, key string) (OrderWithItems, bool, error) {
	var order Order
	err := tx.QueryRowContext(ctx,
		`SELECT id, user_id, status, total, idempotency_key, created_at FROM orders WHERE user_id = $1 AND idempotency_key = $2`,
		userID, key,
	).Scan(&order.ID, &order.UserID, &order.Status, &order.Total, &order.IdempotencyKey, &order.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return OrderWithItems{}, false, nil
	}
	if err != nil {
		return OrderWithItems{}, false, err
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT id, order_id, product_id, quantity, unit_price FROM order_items WHERE order_id = $1 ORDER BY id`,
		order.ID,
	)
	if err != nil {
		return OrderWithItems{}, false, err
	}
	defer rows.Close()
	items := make([]OrderItem, 0)
	for rows.Next() {
		var oi OrderItem
		if err := rows.Scan(&oi.ID, &oi.OrderID, &oi.ProductID, &oi.Quantity, &oi.UnitPrice); err != nil {
			return OrderWithItems{}, false, err
		}
		items = append(items, oi)
	}
	return OrderWithItems{Order: order, Items: items}, true, rows.Err()
}

func parsePriceToCents(price string) (int64, error) {
	s := strings.TrimSpace(price)
	if s == "" || strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("invalid price %q", price)
	}
	parts := strings.Split(s, ".")
	if len(parts) > 2 {
		return 0, fmt.Errorf("invalid price %q", price)
	}
	dollars, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, err
	}
	var cents int64
	if len(parts) == 2 {
		frac := parts[1]
		if len(frac) == 1 {
			frac += "0"
		} else if len(frac) > 2 {
			frac = frac[:2]
		}
		cents, err = strconv.ParseInt(frac, 10, 64)
		if err != nil {
			return 0, err
		}
	}
	return dollars*100 + cents, nil
}

func formatCents(c int64) string {
	return fmt.Sprintf("%d.%02d", c/100, c%100)
}
