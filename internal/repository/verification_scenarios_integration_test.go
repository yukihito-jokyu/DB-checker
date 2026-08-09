//go:build integration

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/yukihito-jokyu/DB-checker/internal/domain"
	"github.com/yukihito-jokyu/DB-checker/test/integration/db"
)

// 外部検証先DDL結合検証
// repository境界の例外: DBMS固有DDLの物理作成・削除はUseCaseから観測できないため実DBで保証する。
func TestVerificationWorkspaceRepositoryDDLIntegration(t *testing.T) {
	targets, err := db.TargetsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range targets {
		t.Run(string(target.Kind), func(t *testing.T) {
			profile, password := integrationWorkspaceProfile(t, target)
			workspaceName := fmt.Sprintf("db_checker_v_i%d", time.Now().UnixNano())
			parentName := integrationWorkspaceSpecialTableName(target.Kind, time.Now().UnixNano())
			childName := fmt.Sprintf("workspace_child_%d", time.Now().UnixNano())
			integrationWorkspaceStructureSeed(t, target, parentName, childName)
			t.Cleanup(func() { integrationWorkspaceStructureCleanup(t, target, parentName, childName) })
			repository := NewVerificationWorkspaceRepository(verificationWorkspaceCredentialsStub{
				password: password,
				found:    true,
			})
			if err := repository.CreateWorkspace(context.Background(), profile, workspaceName); err != nil {
				t.Fatalf("CreateWorkspace() error = %v", err)
			}
			t.Cleanup(func() {
				if err := repository.DeleteWorkspace(context.Background(), profile, workspaceName); err != nil {
					t.Errorf("cleanup DeleteWorkspace() error = %v", err)
				}
			})
			dsn := target.DSN
			if target.Kind == db.MySQL {
				dsn = target.AdminDSN
			}
			database, err := sql.Open(target.DriverName, dsn)
			if err != nil {
				t.Fatalf("sql.Open() error = %v", err)
			}
			defer database.Close()
			if !integrationWorkspaceExists(t, database, target.Kind, workspaceName) {
				t.Fatalf("workspace %q does not exist after create", workspaceName)
			}
			integrationWorkspaceStructureAssert(t, database, target.Kind, workspaceName, parentName, childName)
			if err := repository.DeleteWorkspace(context.Background(), profile, workspaceName); err != nil {
				t.Fatalf("DeleteWorkspace() error = %v", err)
			}
			if integrationWorkspaceExists(t, database, target.Kind, workspaceName) {
				t.Errorf("workspace %q exists after delete", workspaceName)
			}
		})
	}
}

// 検証構造用seed投入
func integrationWorkspaceStructureSeed(t *testing.T, target db.Target, parentName, childName string) {
	t.Helper()
	database, err := sql.Open(target.DriverName, target.DSN)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer database.Close()

	statements := []string{
		"CREATE TABLE " + integrationWorkspaceQualifiedName(target.Kind, "", parentName) + " (id BIGINT PRIMARY KEY " + integrationWorkspaceAutoIncrement(target.Kind) + ", code VARCHAR(40) NOT NULL UNIQUE, amount INT NOT NULL DEFAULT 7, generated_amount INT GENERATED ALWAYS AS (amount + 1) " + integrationWorkspaceGeneratedStorage(target.Kind) + ")",
		"CREATE INDEX " + integrationWorkspaceQuote(target.Kind, "idx_"+parentName) + " ON " + integrationWorkspaceQualifiedName(target.Kind, "", parentName) + " (amount)",
		"CREATE TABLE " + integrationWorkspaceQualifiedName(target.Kind, "", childName) + " (id BIGINT PRIMARY KEY, parent_id BIGINT NOT NULL, CONSTRAINT " + integrationWorkspaceQuote(target.Kind, "fk_"+childName) + " FOREIGN KEY (parent_id) REFERENCES " + integrationWorkspaceQualifiedName(target.Kind, "", parentName) + " (id))",
		"INSERT INTO " + integrationWorkspaceQualifiedName(target.Kind, "", parentName) + " (code, amount) VALUES ('source-row', 3)",
	}
	for _, statement := range statements {
		if _, err := database.ExecContext(context.Background(), statement); err != nil {
			t.Fatalf("seed statement error = %v", err)
		}
	}
	if target.Kind == db.Postgres {
		sequenceName := integrationWorkspaceSequenceName(parentName)
		sequence := integrationWorkspaceQualifiedName(target.Kind, "", sequenceName)
		statement := "CREATE SEQUENCE " + sequence + " START WITH 41"
		if _, err := database.ExecContext(context.Background(), statement); err != nil {
			t.Fatalf("PostgreSQL sequence seed error = %v", err)
		}
		statement = "ALTER TABLE " + integrationWorkspaceQualifiedName(target.Kind, "", parentName) + " ADD COLUMN serial_value BIGINT NOT NULL DEFAULT nextval('" + integrationWorkspaceStringLiteral(sequence) + "'::regclass)"
		if _, err := database.ExecContext(context.Background(), statement); err != nil {
			t.Fatalf("PostgreSQL sequence default seed error = %v", err)
		}
	}
}

// 検証構造用seed削除
func integrationWorkspaceStructureCleanup(t *testing.T, target db.Target, parentName, childName string) {
	t.Helper()
	database, err := sql.Open(target.DriverName, target.DSN)
	if err != nil {
		t.Errorf("cleanup sql.Open() error = %v", err)
		return
	}
	defer database.Close()
	for _, tableName := range []string{
		childName,
		parentName,
	} {
		if _, err := database.ExecContext(context.Background(), "DROP TABLE IF EXISTS "+integrationWorkspaceQualifiedName(target.Kind, "", tableName)); err != nil {
			t.Errorf("cleanup DROP TABLE error = %v", err)
		}
	}
	if target.Kind == db.Postgres {
		if _, err := database.ExecContext(context.Background(), "DROP SEQUENCE IF EXISTS "+integrationWorkspaceQualifiedName(target.Kind, "", integrationWorkspaceSequenceName(parentName))); err != nil {
			t.Errorf("cleanup DROP SEQUENCE error = %v", err)
		}
	}
}

// 複製構造検証
func integrationWorkspaceStructureAssert(t *testing.T, database *sql.DB, kind db.Kind, workspaceName, parentName, childName string) {
	t.Helper()
	parent := integrationWorkspaceQualifiedName(kind, workspaceName, parentName)
	child := integrationWorkspaceQualifiedName(kind, workspaceName, childName)
	var count int
	if err := database.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM "+parent).Scan(&count); err != nil {
		t.Fatalf("workspace row count error = %v", err)
	}
	if count != 0 {
		t.Errorf("workspace row count = %d, want 0", count)
	}
	integrationWorkspaceIndexAssert(t, database, kind, workspaceName, parentName)
	if _, err := database.ExecContext(context.Background(), "INSERT INTO "+child+" (id, parent_id) VALUES (1, 999)"); err == nil {
		t.Error("foreign key insert error = nil, want error")
	}
	if _, err := database.ExecContext(context.Background(), "INSERT INTO "+parent+" (code, amount) VALUES ('duplicate', 4), ('duplicate', 5)"); err == nil {
		t.Error("unique insert error = nil, want error")
	}
	if _, err := database.ExecContext(context.Background(), "INSERT INTO "+parent+" (code) VALUES ('default-row')"); err != nil {
		t.Fatalf("default/generated insert error = %v", err)
	}
	var id, amount, generated int
	if err := database.QueryRowContext(context.Background(), "SELECT id, amount, generated_amount FROM "+parent+" WHERE code = 'default-row'").Scan(&id, &amount, &generated); err != nil {
		t.Fatalf("default/generated query error = %v", err)
	}
	if id <= 0 {
		t.Errorf("auto increment id = %d, want positive value", id)
	}
	if amount != 7 || generated != 8 {
		t.Errorf("default/generated values = (%d, %d), want (7, 8)", amount, generated)
	}
	if kind == db.Postgres {
		integrationWorkspaceSequenceDefaultAssert(t, database, workspaceName, parentName)
	}
}

// 結合テスト用識別子引用
func integrationWorkspaceQuote(kind db.Kind, identifier string) string {
	if kind == db.MySQL {
		return "`" + strings.ReplaceAll(identifier, "`", "``") + "`"
	}

	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}

// 結合テスト用完全識別子
func integrationWorkspaceQualifiedName(kind db.Kind, namespace, tableName string) string {
	if namespace == "" {
		return integrationWorkspaceQuote(kind, tableName)
	}

	return integrationWorkspaceQuote(kind, namespace) + "." + integrationWorkspaceQuote(kind, tableName)
}

// 結合テスト用自動採番定義
func integrationWorkspaceAutoIncrement(kind db.Kind) string {
	if kind == db.MySQL {
		return "AUTO_INCREMENT"
	}

	return "GENERATED BY DEFAULT AS IDENTITY"
}

// 結合テスト用生成列格納定義
func integrationWorkspaceGeneratedStorage(kind db.Kind) string {
	if kind == db.MySQL {
		return "STORED"
	}

	return "STORED"
}

// 特殊文字を含むテーブル名生成
func integrationWorkspaceSpecialTableName(kind db.Kind, seed int64) string {
	if kind == db.MySQL {
		return fmt.Sprintf("workspace_parent`quoted_%d", seed)
	}

	return fmt.Sprintf(`workspace_parent"quoted_%d`, seed)
}

// 非identity sequence名生成
func integrationWorkspaceSequenceName(parentName string) string {
	return "sequence'for_" + parentName
}

// SQL文字列リテラル引用
func integrationWorkspaceStringLiteral(value string) string {
	return strings.ReplaceAll(value, "'", "''")
}

// 複製index存在検証
func integrationWorkspaceIndexAssert(t *testing.T, database *sql.DB, kind db.Kind, workspaceName, parentName string) {
	t.Helper()
	indexName := "idx_" + parentName
	var count int
	var err error
	if kind == db.MySQL {
		err = database.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema = ? AND table_name = ? AND index_name = ?`, workspaceName, parentName, indexName).Scan(&count)
	} else {
		err = database.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM pg_indexes WHERE schemaname = $1 AND tablename = $2 AND indexdef LIKE '%(amount)%'`, workspaceName, parentName).Scan(&count)
	}
	if err != nil {
		t.Fatalf("workspace index query error = %v", err)
	}
	if count != 1 {
		t.Errorf("workspace index count = %d, want 1", count)
	}
}

// 非identity sequence既定値検証
func integrationWorkspaceSequenceDefaultAssert(t *testing.T, database *sql.DB, workspaceName, parentName string) {
	t.Helper()
	var defaultValue string
	err := database.QueryRowContext(context.Background(), `SELECT column_default FROM information_schema.columns WHERE table_schema = $1 AND table_name = $2 AND column_name = 'serial_value'`, workspaceName, parentName).Scan(&defaultValue)
	if err != nil {
		t.Fatalf("workspace sequence default query error = %v", err)
	}
	if !strings.Contains(defaultValue, workspaceName) {
		t.Errorf("workspace sequence default = %q, want workspace reference %q", defaultValue, workspaceName)
	}
}

// 結合検証用プロファイル生成
func integrationWorkspaceProfile(t *testing.T, target db.Target) (domain.Profile, string) {
	t.Helper()
	if target.Kind == db.MySQL {
		config, err := mysql.ParseDSN(target.AdminDSN)
		if err != nil {
			t.Fatalf("mysql.ParseDSN() error = %v", err)
		}
		targetConfig, err := mysql.ParseDSN(target.DSN)
		if err != nil {
			t.Fatalf("mysql.ParseDSN() error = %v", err)
		}
		host, portText, err := splitIntegrationAddress(config.Addr)
		if err != nil {
			t.Fatalf("splitIntegrationAddress() error = %v", err)
		}
		port, err := strconv.Atoi(portText)
		if err != nil {
			t.Fatalf("strconv.Atoi() error = %v", err)
		}
		profile, err := domain.NewProfile("integration-mysql", "integration", domain.DBTypeMySQL, host, port, targetConfig.DBName, "", config.User)
		if err != nil {
			t.Fatalf("NewProfile() error = %v", err)
		}

		return profile, config.Passwd
	}
	parsed, err := url.Parse(target.DSN)
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}
	host, portText, err := splitIntegrationAddress(parsed.Host)
	if err != nil {
		t.Fatalf("splitIntegrationAddress() error = %v", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("strconv.Atoi() error = %v", err)
	}
	password, _ := parsed.User.Password()
	profile, err := domain.NewProfile("integration-postgres", "integration", domain.DBTypePostgres, host, port, parsed.Path[1:], "public", parsed.User.Username())
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}

	return profile, password
}

// 接続先アドレス分解
func splitIntegrationAddress(address string) (string, string, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return "", "", err
	}

	return host, port, nil
}

// 外部検証先存在確認
func integrationWorkspaceExists(t *testing.T, database *sql.DB, kind db.Kind, workspaceName string) bool {
	t.Helper()
	var exists bool
	var err error
	if kind == db.MySQL {
		err = database.QueryRowContext(context.Background(), `SELECT EXISTS(SELECT 1 FROM information_schema.schemata WHERE schema_name = ?)`, workspaceName).Scan(&exists)
	} else {
		err = database.QueryRowContext(context.Background(), `SELECT EXISTS(SELECT 1 FROM information_schema.schemata WHERE schema_name = $1)`, workspaceName).Scan(&exists)
	}
	if err != nil {
		t.Fatalf("workspace existence query error = %v", err)
	}

	return exists
}
