package seed

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/yukihito-jokyu/DB-checker/test/integration/db"
)

// デモ用スキーマ投入
func SeedDemo(ctx context.Context, target db.Target) error {
	database, err := sql.Open(target.DriverName, target.DSN)
	if err != nil {
		return fmt.Errorf("open %s database: %w", target.Kind, err)
	}
	defer database.Close()

	if err := database.PingContext(ctx); err != nil {
		return fmt.Errorf("ping %s database: %w", target.Kind, err)
	}
	for _, statement := range demoStatements(target.Kind) {
		if _, err := database.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("seed %s database: %w", target.Kind, err)
		}
	}

	return nil
}

// デモ用SQL一覧
func demoStatements(kind db.Kind) []string {
	dropStatements := []string{
		"DROP TABLE IF EXISTS demo_order_items",
		"DROP TABLE IF EXISTS demo_orders",
		"DROP TABLE IF EXISTS demo_products",
		"DROP TABLE IF EXISTS demo_customers",
	}
	if kind == db.MySQL {
		statements := append([]string{"SET FOREIGN_KEY_CHECKS = 0"}, dropStatements...)

		return append(statements,
			"SET FOREIGN_KEY_CHECKS = 1",
			"CREATE TABLE demo_customers (id BIGINT NOT NULL PRIMARY KEY, name VARCHAR(100) NOT NULL, email VARCHAR(255) NOT NULL UNIQUE, created_at DATETIME NOT NULL)",
			"CREATE TABLE demo_products (id BIGINT NOT NULL PRIMARY KEY, name VARCHAR(100) NOT NULL, unit_price DECIMAL(10, 2) NOT NULL, active BOOLEAN NOT NULL)",
			"CREATE TABLE demo_orders (id BIGINT NOT NULL PRIMARY KEY, customer_id BIGINT NOT NULL, status VARCHAR(32) NOT NULL, ordered_at DATETIME NOT NULL, CONSTRAINT fk_demo_orders_customer FOREIGN KEY (customer_id) REFERENCES demo_customers (id))",
			"CREATE TABLE demo_order_items (order_id BIGINT NOT NULL, line_number INT NOT NULL, product_id BIGINT NOT NULL, quantity INT NOT NULL, PRIMARY KEY (order_id, line_number), CONSTRAINT fk_demo_order_items_order FOREIGN KEY (order_id) REFERENCES demo_orders (id), CONSTRAINT fk_demo_order_items_product FOREIGN KEY (product_id) REFERENCES demo_products (id))",
			"INSERT INTO demo_customers (id, name, email, created_at) VALUES (1, '山田 花子', 'hanako@example.test', '2026-01-15 09:00:00'), (2, '佐藤 太郎', 'taro@example.test', '2026-02-03 10:30:00')",
			"INSERT INTO demo_products (id, name, unit_price, active) VALUES (1, 'ノートPC', 128000.00, true), (2, 'USB-C ハブ', 6800.00, true), (3, '旧モデル', 1200.00, false)",
			"INSERT INTO demo_orders (id, customer_id, status, ordered_at) VALUES (1001, 1, 'paid', '2026-03-01 12:00:00'), (1002, 2, 'pending', '2026-03-03 15:20:00')",
			"INSERT INTO demo_order_items (order_id, line_number, product_id, quantity) VALUES (1001, 1, 1, 1), (1001, 2, 2, 2), (1002, 1, 3, 1)",
		)
	}

	return append(dropStatements,
		"CREATE TABLE demo_customers (id BIGINT PRIMARY KEY, name VARCHAR(100) NOT NULL, email VARCHAR(255) NOT NULL UNIQUE, created_at TIMESTAMP NOT NULL)",
		"CREATE TABLE demo_products (id BIGINT PRIMARY KEY, name VARCHAR(100) NOT NULL, unit_price NUMERIC(10, 2) NOT NULL, active BOOLEAN NOT NULL)",
		"CREATE TABLE demo_orders (id BIGINT PRIMARY KEY, customer_id BIGINT NOT NULL, status VARCHAR(32) NOT NULL, ordered_at TIMESTAMP NOT NULL, CONSTRAINT fk_demo_orders_customer FOREIGN KEY (customer_id) REFERENCES demo_customers (id))",
		"CREATE TABLE demo_order_items (order_id BIGINT NOT NULL, line_number INTEGER NOT NULL, product_id BIGINT NOT NULL, quantity INTEGER NOT NULL, PRIMARY KEY (order_id, line_number), CONSTRAINT fk_demo_order_items_order FOREIGN KEY (order_id) REFERENCES demo_orders (id), CONSTRAINT fk_demo_order_items_product FOREIGN KEY (product_id) REFERENCES demo_products (id))",
		"INSERT INTO demo_customers (id, name, email, created_at) VALUES (1, '山田 花子', 'hanako@example.test', '2026-01-15 09:00:00'), (2, '佐藤 太郎', 'taro@example.test', '2026-02-03 10:30:00')",
		"INSERT INTO demo_products (id, name, unit_price, active) VALUES (1, 'ノートPC', 128000.00, true), (2, 'USB-C ハブ', 6800.00, true), (3, '旧モデル', 1200.00, false)",
		"INSERT INTO demo_orders (id, customer_id, status, ordered_at) VALUES (1001, 1, 'paid', '2026-03-01 12:00:00'), (1002, 2, 'pending', '2026-03-03 15:20:00')",
		"INSERT INTO demo_order_items (order_id, line_number, product_id, quantity) VALUES (1001, 1, 1, 1), (1001, 2, 2, 2), (1002, 1, 3, 1)",
	)
}
