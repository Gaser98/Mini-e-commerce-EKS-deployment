-- Optional sample seed data for local development and demos.
INSERT INTO categories (name) VALUES ('Electronics'), ('Accessories')
ON CONFLICT (name) DO NOTHING;

INSERT INTO products (sku, name, description, price, stock_quantity, available) VALUES
  ('SKU-LAPTOP-001', 'ProBook 14 Laptop', '14-inch developer laptop with 32GB RAM', 1299.00, 25, true),
  ('SKU-HEADPHONES-002', 'Studio ANC Headphones', 'Wireless active noise-cancelling headphones', 249.50, 50, true),
  ('SKU-KEYBOARD-003', 'Mechanical Keyboard 75%', 'Hot-swappable tactile mechanical keyboard', 149.00, 40, true),
  ('SKU-MOUSE-004', 'Ergonomic Wireless Mouse', 'Low-latency rechargeable mouse', 79.99, 100, true)
ON CONFLICT (sku) DO NOTHING;
