//go:build integration

package usecase

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/yukihito-jokyu/DB-checker/internal/domain"
	apperr "github.com/yukihito-jokyu/DB-checker/internal/errors"
	"github.com/yukihito-jokyu/DB-checker/internal/repository"
	"github.com/yukihito-jokyu/DB-checker/test/integration/db"
)

type workspaceSQLIntegrationRepository struct {
	*integrationAppRepository
	states *repository.SQLiteVerificationScenarioRepository
}

const (
	workspaceSQLIntegrationMaxRows  = 1000
	workspaceSQLIntegrationMaxBytes = 4 * 1024 * 1024
)

// 現在ワークスペース取得
func (r workspaceSQLIntegrationRepository) GetCurrentVerificationWorkspace(ctx context.Context, profileID string) (string, bool, error) {
	return r.states.GetCurrentVerificationWorkspace(ctx, profileID)
}

// ワークスペース状態取得
func (r workspaceSQLIntegrationRepository) GetVerificationWorkspace(ctx context.Context, profileID, scenarioID string) (string, string, bool, error) {
	return r.states.GetVerificationWorkspace(ctx, profileID, scenarioID)
}

// ワークスペースSQL実行
func (r workspaceSQLIntegrationRepository) ExecuteWorkspaceSQL(ctx context.Context, profile domain.Profile, credential, workspaceName, query string, kind domain.WorkspaceSQLKind) (domain.WorkspaceSQLResult, error) {
	return r.AppRepository.ExecuteWorkspaceSQL(ctx, profile, credential, workspaceName, query, kind)
}

// ワークスペース実行計画取得
func (r workspaceSQLIntegrationRepository) ExplainWorkspaceSQL(ctx context.Context, profile domain.Profile, credential, workspaceName, query string) (string, error) {
	return r.AppRepository.ExplainWorkspaceSQL(ctx, profile, credential, workspaceName, query)
}

// ワークスペースSQL実行結合検証
func TestWorkspaceSQLUseCaseExecuteSQLIntegration(t *testing.T) {
	targets, err := db.TargetsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range targets {
		t.Run(string(target.Kind), func(t *testing.T) {
			ctx := context.Background()
			appRepository, profile, _ := integrationInspectionRepository(t, target)
			if target.Kind == db.MySQL {
				adminConfig, parseErr := mysql.ParseDSN(target.AdminDSN)
				if parseErr != nil {
					t.Fatalf("mysql.ParseDSN() error = %v", parseErr)
				}
				profile.User = adminConfig.User
				activeID := profile.ID
				if err := appRepository.SaveProfiles([]domain.Profile{
					profile,
				}, &activeID); err != nil {
					t.Fatalf("SaveProfiles() error = %v", err)
				}
				if err := appRepository.SetCredential(profile.ID, adminConfig.Passwd); err != nil {
					t.Fatalf("SetCredential() error = %v", err)
				}
			}
			states := repository.NewSQLiteVerificationScenarioRepository(t.TempDir())
			if err := states.Initialize(ctx); err != nil {
				t.Fatalf("Initialize() error = %v", err)
			}
			scenario, err := domain.NewVerificationScenario("scenario", "SQL結合検証", "workspace_sql", []byte(`{}`), nil, time.Now().UTC(), time.Now().UTC())
			if err != nil {
				t.Fatalf("NewVerificationScenario() error = %v", err)
			}
			if err := states.CreateVerificationScenario(ctx, profile.ID, scenario); err != nil {
				t.Fatalf("CreateVerificationScenario() error = %v", err)
			}
			workspaceRepositoryAdapter := workspaceSQLIntegrationRepository{
				integrationAppRepository: appRepository,
				states:                   states,
			}
			useCase := NewWorkspaceSQLUseCase(workspaceRepositoryAdapter)
			tableName := fmt.Sprintf("workspace_sql_%d", time.Now().UnixNano())
			workspaceName := fmt.Sprintf("verification_sql_%d", time.Now().UnixNano())
			database := integrationDatabase(t, target)
			if target.Kind == db.MySQL {
				database.Close()
				adminConfig, parseErr := mysql.ParseDSN(target.AdminDSN)
				if parseErr != nil {
					t.Fatalf("mysql.ParseDSN() error = %v", parseErr)
				}
				adminConfig.DBName = profile.Database
				adminConfig.MultiStatements = true
				var openErr error
				database, openErr = sql.Open(target.DriverName, adminConfig.FormatDSN())
				if openErr != nil {
					t.Fatalf("sql.Open() error = %v", openErr)
				}
				if pingErr := database.Ping(); pingErr != nil {
					t.Fatalf("database.Ping() error = %v", pingErr)
				}
			}
			t.Cleanup(func() { database.Close() })
			t.Cleanup(func() { workspaceSQLIntegrationCleanup(t, database, target.Kind, workspaceName, tableName) })
			workspaceSQLIntegrationSeed(t, database, target.Kind, tableName)

			if _, err := useCase.ExecuteSQL(ctx, "INSERT INTO "+workspaceSQLIntegrationQuote(target.Kind, tableName)+" (id, value) VALUES (2, 'normal')"); err != nil {
				t.Fatalf("normal ExecuteSQL() error = %v", err)
			}
			workspaceRepository := repository.NewVerificationWorkspaceRepository(appRepository)
			if err := workspaceRepository.CreateWorkspace(ctx, profile, workspaceName); err != nil {
				t.Fatalf("CreateWorkspace() error = %v", err)
			}
			if err := states.SaveVerificationWorkspace(ctx, profile.ID, "scenario", workspaceName, "test"); err != nil {
				t.Fatalf("SaveVerificationWorkspace() error = %v", err)
			}
			if err := states.SaveCurrentVerificationWorkspace(ctx, profile.ID, "scenario"); err != nil {
				t.Fatalf("SaveCurrentVerificationWorkspace() error = %v", err)
			}
			if _, err := useCase.ExecuteSQL(ctx, "INSERT INTO "+workspaceSQLIntegrationQuote(target.Kind, tableName)+" (id, value) VALUES (3, 'test')"); err != nil {
				t.Fatalf("test ExecuteSQL() error = %v", err)
			}
			if got := workspaceSQLIntegrationCount(t, database, target.Kind, "", tableName); got != 2 {
				t.Errorf("normal row count = %d, want 2", got)
			}
			if got := workspaceSQLIntegrationCount(t, database, target.Kind, workspaceName, tableName); got != 1 {
				t.Errorf("test row count = %d, want 1", got)
			}
			for _, query := range []string{
				"CREATE TABLE rejected (id INT)",
				"SELECT 1; SELECT 2",
				workspaceSQLIntegrationOutsideQuery(target.Kind),
			} {
				_, err := useCase.ExecuteSQL(ctx, query)
				if !apperr.IsCode(err, apperr.CodeSQLRejected) {
					t.Errorf("ExecuteSQL(%q) error = %v, want %s", query, err, apperr.CodeSQLRejected)
				}
			}
			workspaceSQLIntegrationQualifiedFunctionRejected(t, useCase, database, target.Kind, profile.Database, tableName)
			workspaceSQLIntegrationSelectLimits(t, useCase, database, target.Kind, workspaceName)
		})
	}
}

// ワークスペース実行計画取得結合検証
func TestWorkspaceSQLUseCaseExplainSQLIntegration(t *testing.T) {
	targets, err := db.TargetsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range targets {
		t.Run(string(target.Kind), func(t *testing.T) {
			ctx := context.Background()
			appRepository, profile, _ := integrationInspectionRepository(t, target)
			if target.Kind == db.MySQL {
				adminConfig, parseErr := mysql.ParseDSN(target.AdminDSN)
				if parseErr != nil {
					t.Fatalf("mysql.ParseDSN() error = %v", parseErr)
				}
				profile.User = adminConfig.User
				activeID := profile.ID
				if err := appRepository.SaveProfiles([]domain.Profile{profile}, &activeID); err != nil {
					t.Fatalf("SaveProfiles() error = %v", err)
				}
				if err := appRepository.SetCredential(profile.ID, adminConfig.Passwd); err != nil {
					t.Fatalf("SetCredential() error = %v", err)
				}
			}
			states := repository.NewSQLiteVerificationScenarioRepository(t.TempDir())
			if err := states.Initialize(ctx); err != nil {
				t.Fatalf("Initialize() error = %v", err)
			}
			scenario, err := domain.NewVerificationScenario("scenario", "計画結合検証", "workspace_plan", []byte(`{}`), nil, time.Now().UTC(), time.Now().UTC())
			if err != nil {
				t.Fatalf("NewVerificationScenario() error = %v", err)
			}
			if err := states.CreateVerificationScenario(ctx, profile.ID, scenario); err != nil {
				t.Fatalf("CreateVerificationScenario() error = %v", err)
			}
			adapter := workspaceSQLIntegrationRepository{
				integrationAppRepository: appRepository,
				states:                   states,
			}
			useCase := NewWorkspaceSQLUseCase(adapter)
			tableName := fmt.Sprintf("workspace_plan_%d", time.Now().UnixNano())
			workspaceName := fmt.Sprintf("verification_plan_%d", time.Now().UnixNano())
			database := integrationDatabase(t, target)
			if target.Kind == db.MySQL {
				database.Close()
				adminConfig, parseErr := mysql.ParseDSN(target.AdminDSN)
				if parseErr != nil {
					t.Fatalf("mysql.ParseDSN() error = %v", parseErr)
				}
				adminConfig.DBName = profile.Database
				var openErr error
				database, openErr = sql.Open(target.DriverName, adminConfig.FormatDSN())
				if openErr != nil {
					t.Fatalf("sql.Open() error = %v", openErr)
				}
			}
			t.Cleanup(func() { database.Close() })
			t.Cleanup(func() { workspaceSQLIntegrationCleanup(t, database, target.Kind, workspaceName, tableName) })
			workspaceSQLIntegrationSeed(t, database, target.Kind, tableName)

			query := "SELECT id, value FROM " + workspaceSQLIntegrationQuote(target.Kind, tableName) + " WHERE id = 1"
			workspaceSQLIntegrationAssertPlan(t, useCase, query)

			workspaceRepository := repository.NewVerificationWorkspaceRepository(appRepository)
			if err := workspaceRepository.CreateWorkspace(ctx, profile, workspaceName); err != nil {
				t.Fatalf("CreateWorkspace() error = %v", err)
			}
			if err := states.SaveVerificationWorkspace(ctx, profile.ID, "scenario", workspaceName, "test"); err != nil {
				t.Fatalf("SaveVerificationWorkspace() error = %v", err)
			}
			if err := states.SaveCurrentVerificationWorkspace(ctx, profile.ID, "scenario"); err != nil {
				t.Fatalf("SaveCurrentVerificationWorkspace() error = %v", err)
			}
			if _, err := useCase.ExecuteSQL(ctx, "INSERT INTO "+workspaceSQLIntegrationQuote(target.Kind, tableName)+" (id, value) VALUES (1, 'workspace')"); err != nil {
				t.Fatalf("test ExecuteSQL() error = %v", err)
			}
			workspaceSQLIntegrationAssertPlan(t, useCase, query)

			for _, rejected := range []string{
				"UPDATE " + workspaceSQLIntegrationQuote(target.Kind, tableName) + " SET value = 'updated'",
				"CREATE TABLE rejected (id INT)",
				"SELECT 1; SELECT 2",
			} {
				_, err := useCase.ExplainSQL(ctx, rejected)
				if !apperr.IsCode(err, apperr.CodeSQLRejected) {
					t.Errorf("ExplainSQL(%q) error = %v, want %s", rejected, err, apperr.CodeSQLRejected)
				}
			}
		})
	}
}

// 結合検証用実行計画確認
func workspaceSQLIntegrationAssertPlan(t *testing.T, useCase *WorkspaceSQLUseCase, query string) {
	t.Helper()
	plan, err := useCase.ExplainSQL(context.Background(), query)
	if err != nil {
		t.Fatalf("ExplainSQL() error = %v", err)
	}
	if len(plan.Nodes) == 0 {
		t.Fatal("Nodes length = 0, want at least 1")
	}
	if plan.RawPlan == "" {
		t.Error("RawPlan = empty, want database plan")
	}
	if executionPlanHasActualValues(plan.Nodes) {
		t.Error("plan actual values found, want nil without EXPLAIN ANALYZE")
	}
}

// 実行計画実測値有無
func executionPlanHasActualValues(nodes []domain.ExecutionPlanNode) bool {
	for _, node := range nodes {
		if node.ActualRows != nil || node.ActualTimeMS != nil || executionPlanHasActualValues(node.Children) {
			return true
		}
	}

	return false
}

// 結合検証用修飾関数拒否
func workspaceSQLIntegrationQualifiedFunctionRejected(t *testing.T, useCase *WorkspaceSQLUseCase, database *sql.DB, kind db.Kind, databaseName, tableName string) {
	t.Helper()
	functionName := "workspace_sql_side_effect"
	qualifiedTable := workspaceSQLIntegrationQualifiedName(kind, "", tableName)
	if kind == db.MySQL {
		statement := "CREATE FUNCTION " + workspaceSQLIntegrationQualifiedName(kind, databaseName, functionName) + "() RETURNS INT DETERMINISTIC MODIFIES SQL DATA BEGIN INSERT INTO " + qualifiedTable + " (id, value) VALUES (99, 'function'); RETURN 1; END"
		if _, err := database.ExecContext(context.Background(), statement); err != nil {
			t.Fatalf("CREATE FUNCTION error = %v", err)
		}
		t.Cleanup(func() {
			_, _ = database.ExecContext(context.Background(), "DROP FUNCTION IF EXISTS "+workspaceSQLIntegrationQualifiedName(kind, databaseName, functionName))
		})
	} else {
		statement := "CREATE FUNCTION " + workspaceSQLIntegrationQualifiedName(kind, "public", functionName) + "() RETURNS INT LANGUAGE plpgsql VOLATILE AS $$ BEGIN INSERT INTO " + qualifiedTable + " (id, value) VALUES (99, 'function'); RETURN 1; END; $$"
		if _, err := database.ExecContext(context.Background(), statement); err != nil {
			t.Fatalf("CREATE FUNCTION error = %v", err)
		}
		t.Cleanup(func() {
			_, _ = database.ExecContext(context.Background(), "DROP FUNCTION IF EXISTS "+workspaceSQLIntegrationQualifiedName(kind, "public", functionName)+"()")
		})
	}
	before := workspaceSQLIntegrationCount(t, database, kind, "", tableName)
	query := "SELECT " + workspaceSQLIntegrationQualifiedName(kind, databaseName, functionName) + "()"
	if kind == db.Postgres {
		query = "SELECT " + workspaceSQLIntegrationQualifiedName(kind, "public", functionName) + "()"
	}
	_, err := useCase.ExecuteSQL(context.Background(), query)
	if !apperr.IsCode(err, apperr.CodeSQLRejected) {
		t.Errorf("ExecuteSQL(%q) error = %v, want %s", query, err, apperr.CodeSQLRejected)
	}
	if got := workspaceSQLIntegrationCount(t, database, kind, "", tableName); got != before {
		t.Errorf("normal row count after rejected function = %d, want %d", got, before)
	}
}

// 結合検証用SELECT上限
func workspaceSQLIntegrationSelectLimits(t *testing.T, useCase *WorkspaceSQLUseCase, database *sql.DB, kind db.Kind, workspaceName string) {
	t.Helper()
	tableName := "workspace_sql_limits"
	qualifiedName := workspaceSQLIntegrationQualifiedName(kind, workspaceName, tableName)
	valueType := "TEXT"
	if kind == db.MySQL {
		valueType = "LONGTEXT"
	}
	if _, err := database.ExecContext(context.Background(), "CREATE TABLE "+qualifiedName+" (id INT PRIMARY KEY, value "+valueType+")"); err != nil {
		t.Fatalf("CREATE TABLE for limits error = %v", err)
	}
	t.Cleanup(func() { _, _ = database.ExecContext(context.Background(), "DROP TABLE IF EXISTS "+qualifiedName) })
	for id := 1; id <= workspaceSQLIntegrationMaxRows+1; id++ {
		if _, err := database.ExecContext(context.Background(), "INSERT INTO "+qualifiedName+" (id, value) VALUES ("+workspaceSQLIntegrationPlaceholder(kind, 1)+", "+workspaceSQLIntegrationPlaceholder(kind, 2)+")", id, "small"); err != nil {
			t.Fatalf("INSERT limit row error = %v", err)
		}
	}
	result, err := useCase.ExecuteSQL(context.Background(), "SELECT id, value FROM "+workspaceSQLIntegrationQuote(kind, tableName)+" ORDER BY id")
	if err != nil {
		t.Fatalf("ExecuteSQL() row limit error = %v", err)
	}
	if !result.Truncated {
		t.Error("Truncated = false, want true for 1001 rows")
	}
	if got := len(result.Rows); got != workspaceSQLIntegrationMaxRows {
		t.Errorf("row count = %d, want %d", got, workspaceSQLIntegrationMaxRows)
	}
	if _, err := database.ExecContext(context.Background(), "INSERT INTO "+qualifiedName+" (id, value) VALUES ("+workspaceSQLIntegrationPlaceholder(kind, 1)+", "+workspaceSQLIntegrationPlaceholder(kind, 2)+")", workspaceSQLIntegrationMaxRows+2, strings.Repeat("x", workspaceSQLIntegrationMaxBytes)); err != nil {
		t.Fatalf("INSERT oversized row error = %v", err)
	}
	result, err = useCase.ExecuteSQL(context.Background(), "SELECT value FROM "+workspaceSQLIntegrationQuote(kind, tableName)+" WHERE id = "+fmt.Sprint(workspaceSQLIntegrationMaxRows+2))
	if err != nil {
		t.Fatalf("ExecuteSQL() byte limit error = %v", err)
	}
	if !result.Truncated {
		t.Error("Truncated = false, want true for oversized row")
	}
	if got := len(result.Rows); got != 0 {
		t.Errorf("row count = %d, want 0", got)
	}
	encoded, err := json.Marshal(result.Rows)
	if err != nil {
		t.Fatalf("Marshal(rows) error = %v", err)
	}
	if got := len(encoded); got > workspaceSQLIntegrationMaxBytes {
		t.Errorf("response bytes = %d, want <= %d", got, workspaceSQLIntegrationMaxBytes)
	}
}

// 結合検証用テーブル作成
func workspaceSQLIntegrationSeed(t *testing.T, database *sql.DB, kind db.Kind, tableName string) {
	t.Helper()
	statement := "CREATE TABLE " + workspaceSQLIntegrationQuote(kind, tableName) + " (id INT PRIMARY KEY, value VARCHAR(40))"
	if _, err := database.ExecContext(context.Background(), statement); err != nil {
		t.Fatalf("CREATE TABLE error = %v", err)
	}
	if _, err := database.ExecContext(context.Background(), "INSERT INTO "+workspaceSQLIntegrationQuote(kind, tableName)+" (id, value) VALUES (1, 'source')"); err != nil {
		t.Fatalf("seed INSERT error = %v", err)
	}
}

// 結合検証用識別子引用
func workspaceSQLIntegrationQuote(kind db.Kind, name string) string {
	if kind == db.MySQL {
		return "`" + strings.ReplaceAll(name, "`", "``") + "`"
	}

	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// 結合検証用修飾識別子
func workspaceSQLIntegrationQualifiedName(kind db.Kind, namespace, name string) string {
	if namespace == "" {
		return workspaceSQLIntegrationQuote(kind, name)
	}

	return workspaceSQLIntegrationQuote(kind, namespace) + "." + workspaceSQLIntegrationQuote(kind, name)
}

// 結合検証用プレースホルダー
func workspaceSQLIntegrationPlaceholder(kind db.Kind, index int) string {
	if kind == db.Postgres {
		return "$" + fmt.Sprint(index)
	}

	return "?"
}

// 結合検証用件数取得
func workspaceSQLIntegrationCount(t *testing.T, database *sql.DB, kind db.Kind, namespace, tableName string) int {
	t.Helper()
	name := workspaceSQLIntegrationQuote(kind, tableName)
	if namespace != "" {
		name = workspaceSQLIntegrationQuote(kind, namespace) + "." + name
	}
	var count int
	if err := database.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM "+name).Scan(&count); err != nil {
		t.Fatalf("count query error = %v", err)
	}

	return count
}

// 結合検証用対象外namespace参照
func workspaceSQLIntegrationOutsideQuery(kind db.Kind) string {
	if kind == db.MySQL {
		return "SELECT * FROM mysql.user"
	}

	return "SELECT * FROM pg_catalog.pg_class"
}

// 結合検証用後始末
func workspaceSQLIntegrationCleanup(t *testing.T, database *sql.DB, kind db.Kind, workspaceName, tableName string) {
	t.Helper()
	if kind == db.MySQL {
		_, _ = database.ExecContext(context.Background(), "DROP DATABASE IF EXISTS "+workspaceSQLIntegrationQuote(kind, workspaceName))
	} else {
		_, _ = database.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+workspaceSQLIntegrationQuote(kind, workspaceName)+" CASCADE")
	}
	_, _ = database.ExecContext(context.Background(), "DROP TABLE IF EXISTS "+workspaceSQLIntegrationQuote(kind, tableName))
}
