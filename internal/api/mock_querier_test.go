package api_test

import (
	"context"
	"database/sql"

	"db-design-project/internal/db"
)

type mockStore struct {
	pingFn                  func(ctx context.Context) error
	getUserByEmailFn        func(ctx context.Context, email string) (db.User, error)
	createUserFn            func(ctx context.Context, arg db.CreateUserParams) (db.User, error)
	listAvailableProductsFn func(ctx context.Context, arg db.ListAvailableProductsParams) ([]db.Product, error)
	getProductByIDFn        func(ctx context.Context, id int32) (db.Product, error)
	createProductFn         func(ctx context.Context, arg db.CreateProductParams) (db.Product, error)
	placeOrderFn            func(ctx context.Context, arg db.PlaceOrderParams) (db.OrderWithItems, error)
	getOrderWithItemsFn     func(ctx context.Context, userID, orderID int32) (db.OrderWithItems, error)
	listOrdersByUserFn      func(ctx context.Context, userID int32) ([]db.Order, error)
}

func (m *mockStore) Ping(ctx context.Context) error {
	if m.pingFn != nil {
		return m.pingFn(ctx)
	}
	return nil
}

func (m *mockStore) PlaceOrder(ctx context.Context, arg db.PlaceOrderParams) (db.OrderWithItems, error) {
	if m.placeOrderFn != nil {
		return m.placeOrderFn(ctx, arg)
	}
	return db.OrderWithItems{}, nil
}

func (m *mockStore) GetOrderWithItems(ctx context.Context, userID, orderID int32) (db.OrderWithItems, error) {
	if m.getOrderWithItemsFn != nil {
		return m.getOrderWithItemsFn(ctx, userID, orderID)
	}
	return db.OrderWithItems{}, db.ErrOrderNotFound
}

func (m *mockStore) GetUserByEmail(ctx context.Context, email string) (db.User, error) {
	if m.getUserByEmailFn != nil {
		return m.getUserByEmailFn(ctx, email)
	}
	return db.User{}, sql.ErrNoRows
}

func (m *mockStore) CreateUser(ctx context.Context, arg db.CreateUserParams) (db.User, error) {
	if m.createUserFn != nil {
		return m.createUserFn(ctx, arg)
	}
	return db.User{ID: 1, Email: arg.Email, FullName: arg.FullName}, nil
}

func (m *mockStore) ListAvailableProducts(ctx context.Context, arg db.ListAvailableProductsParams) ([]db.Product, error) {
	if m.listAvailableProductsFn != nil {
		return m.listAvailableProductsFn(ctx, arg)
	}
	return []db.Product{}, nil
}

func (m *mockStore) GetProductByID(ctx context.Context, id int32) (db.Product, error) {
	if m.getProductByIDFn != nil {
		return m.getProductByIDFn(ctx, id)
	}
	return db.Product{}, sql.ErrNoRows
}

func (m *mockStore) CreateProduct(ctx context.Context, arg db.CreateProductParams) (db.Product, error) {
	if m.createProductFn != nil {
		return m.createProductFn(ctx, arg)
	}
	return db.Product{ID: 1, Sku: arg.Sku, Name: arg.Name, Price: arg.Price, StockQuantity: arg.StockQuantity, Available: arg.Available}, nil
}

func (m *mockStore) ListOrdersByUser(ctx context.Context, userID int32) ([]db.Order, error) {
	if m.listOrdersByUserFn != nil {
		return m.listOrdersByUserFn(ctx, userID)
	}
	return []db.Order{}, nil
}

// Unused Querier methods
func (m *mockStore) AddOrderItem(context.Context, db.AddOrderItemParams) (db.OrderItem, error) { return db.OrderItem{}, nil }
func (m *mockStore) CalculateOrderTotal(context.Context, int32) (string, error)               { return "0.00", nil }
func (m *mockStore) CreateOrder(context.Context, db.CreateOrderParams) (db.Order, error)      { return db.Order{}, nil }
func (m *mockStore) GetOrderByID(context.Context, int32) (db.Order, error)                    { return db.Order{}, nil }
func (m *mockStore) GetProductsByCategory(context.Context, int32) ([]db.Product, error)       { return nil, nil }
func (m *mockStore) GetUserByID(context.Context, int32) (db.User, error)                      { return db.User{}, nil }
func (m *mockStore) ListCategories(context.Context) ([]db.Category, error)                    { return nil, nil }
func (m *mockStore) ListOrderItems(context.Context, int32) ([]db.ListOrderItemsRow, error)    { return nil, nil }
func (m *mockStore) SearchProductsByName(context.Context, sql.NullString) ([]db.Product, error) { return nil, nil }
func (m *mockStore) UpdateOrderStatus(context.Context, db.UpdateOrderStatusParams) error      { return nil }
