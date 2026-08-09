//go:build integration

package usecase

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
	apperr "github.com/yukihito-jokyu/DB-checker/internal/errors"
	"github.com/yukihito-jokyu/DB-checker/internal/repository"
	"github.com/yukihito-jokyu/DB-checker/test/integration/db"
)

type verificationWorkspaceIntegrationCredentials struct {
	password string
	calls    *int
}

// 結合テスト用資格情報取得
func (c verificationWorkspaceIntegrationCredentials) GetCredential(string) (string, bool, error) {
	if c.calls != nil {
		*c.calls++
	}

	return c.password, true, nil
}

// 検証ワークスペース開始結合検証
func TestVerificationScenarioUseCaseEnterVerificationWorkspaceIntegration(t *testing.T) {
	targets, err := db.TargetsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range targets {
		t.Run(string(target.Kind), func(t *testing.T) {
			profile, password := verificationWorkspaceIntegrationProfile(t, target)
			stateRepository := repository.NewSQLiteVerificationScenarioRepository(t.TempDir())
			if err := stateRepository.Initialize(context.Background()); err != nil {
				t.Fatalf("Initialize() error = %v", err)
			}
			scenarioA, err := domain.NewVerificationScenario("scenario-integration-a", "結合検証A", "orders", []byte(`{}`), nil, time.Now().UTC(), time.Now().UTC())
			if err != nil {
				t.Fatalf("NewVerificationScenario() error = %v", err)
			}
			scenarioB, err := domain.NewVerificationScenario("scenario-integration-b", "結合検証B", "orders", []byte(`{}`), nil, time.Now().UTC(), time.Now().UTC())
			if err != nil {
				t.Fatalf("NewVerificationScenario() error = %v", err)
			}
			if err := stateRepository.CreateVerificationScenario(context.Background(), profile.ID, scenarioA); err != nil {
				t.Fatalf("CreateVerificationScenario() error = %v", err)
			}
			if err := stateRepository.CreateVerificationScenario(context.Background(), profile.ID, scenarioB); err != nil {
				t.Fatalf("CreateVerificationScenario() error = %v", err)
			}
			workspaceRepository := repository.NewVerificationWorkspaceRepository(verificationWorkspaceIntegrationCredentials{password: password})
			useCase := NewVerificationScenarioUseCase(verificationScenarioProfilesStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID: stringPointer(profile.ID),
			}, stateRepository, workspaceRepository)

			workspaceNameA, err := useCase.EnterVerificationWorkspace(context.Background(), scenarioA.ID)
			if err != nil {
				t.Fatalf("EnterVerificationWorkspace() error = %v", err)
			}
			t.Cleanup(func() {
				if err := workspaceRepository.DeleteWorkspace(context.Background(), profile, workspaceNameA); err != nil {
					t.Errorf("cleanup DeleteWorkspace() error = %v", err)
				}
			})
			verificationWorkspaceIntegrationExists(t, target, workspaceNameA)

			reusedName, err := useCase.EnterVerificationWorkspace(context.Background(), scenarioA.ID)
			if err != nil {
				t.Fatalf("EnterVerificationWorkspace() reuse error = %v", err)
			}
			if reusedName != workspaceNameA {
				t.Errorf("EnterVerificationWorkspace() reuse = %q, want %q", reusedName, workspaceNameA)
			}
			verificationWorkspaceIntegrationMarkerCreate(t, target, workspaceNameA)
			workspace, err := useCase.ExitVerificationWorkspace(context.Background())
			if err != nil {
				t.Fatalf("ExitVerificationWorkspace() error = %v", err)
			}
			if got := workspace.Mode; got != "normal" {
				t.Errorf("ExitVerificationWorkspace() Mode = %q, want %q", got, "normal")
			}
			if err := stateRepository.SaveCurrentVerificationWorkspace(context.Background(), profile.ID, scenarioA.ID); err != nil {
				t.Fatalf("SaveCurrentVerificationWorkspace() stale row error = %v", err)
			}
			workspace, err = useCase.ExitVerificationWorkspace(context.Background())
			if err != nil {
				t.Fatalf("ExitVerificationWorkspace() stale row recovery error = %v", err)
			}
			if got := workspace.Mode; got != "normal" {
				t.Errorf("ExitVerificationWorkspace() stale row recovery Mode = %q, want %q", got, "normal")
			}
			_, currentFound, err := stateRepository.GetCurrentVerificationWorkspace(context.Background(), profile.ID)
			if err != nil {
				t.Fatalf("GetCurrentVerificationWorkspace() after stale row recovery error = %v", err)
			}
			if currentFound {
				t.Error("GetCurrentVerificationWorkspace() after stale row recovery found = true, want false")
			}
			inactiveName, err := useCase.EnterVerificationWorkspace(context.Background(), scenarioA.ID)
			if err != nil {
				t.Fatalf("EnterVerificationWorkspace() inactive reuse error = %v", err)
			}
			if inactiveName != workspaceNameA {
				t.Errorf("EnterVerificationWorkspace() inactive reuse = %q, want %q", inactiveName, workspaceNameA)
			}
			verificationWorkspaceIntegrationMarkerAssert(t, target, workspaceNameA)

			workspaceNameB, err := useCase.EnterVerificationWorkspace(context.Background(), scenarioB.ID)
			if err != nil {
				t.Fatalf("EnterVerificationWorkspace() scenario B error = %v", err)
			}
			t.Cleanup(func() {
				if err := workspaceRepository.DeleteWorkspace(context.Background(), profile, workspaceNameB); err != nil {
					t.Errorf("cleanup scenario B DeleteWorkspace() error = %v", err)
				}
			})
			if workspaceNameB == workspaceNameA {
				t.Errorf("workspace names = %q and %q, want distinct names", workspaceNameA, workspaceNameB)
			}
			verificationWorkspaceIntegrationExists(t, target, workspaceNameB)
			verificationWorkspaceIntegrationMarkerAbsentAssert(t, target, workspaceNameB)
		})
	}
}

// 非loopback接続先の検証ワークスペース開始拒否結合検証
func TestVerificationScenarioUseCaseEnterVerificationWorkspaceRejectsNonLoopbackProfileIntegration(t *testing.T) {
	targets, err := db.TargetsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range targets {
		t.Run(string(target.Kind), func(t *testing.T) {
			profile, password := verificationWorkspaceIntegrationProfile(t, target)
			profile.Host = "192.0.2.1"
			stateRepository := repository.NewSQLiteVerificationScenarioRepository(t.TempDir())
			if err := stateRepository.Initialize(context.Background()); err != nil {
				t.Fatalf("Initialize() error = %v", err)
			}
			scenario, err := domain.NewVerificationScenario("scenario-non-loopback", "非loopback拒否", "orders", []byte(`{}`), nil, time.Now().UTC(), time.Now().UTC())
			if err != nil {
				t.Fatalf("NewVerificationScenario() error = %v", err)
			}
			if err := stateRepository.CreateVerificationScenario(context.Background(), profile.ID, scenario); err != nil {
				t.Fatalf("CreateVerificationScenario() error = %v", err)
			}
			credentialCalls := 0
			workspaceRepository := repository.NewVerificationWorkspaceRepository(verificationWorkspaceIntegrationCredentials{
				password: password,
				calls:    &credentialCalls,
			})
			useCase := NewVerificationScenarioUseCase(verificationScenarioProfilesStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID: stringPointer(profile.ID),
			}, stateRepository, workspaceRepository)

			_, err = useCase.EnterVerificationWorkspace(context.Background(), scenario.ID)
			if !apperr.IsCode(err, apperr.CodeVerificationNamespaceFailed) {
				t.Errorf("EnterVerificationWorkspace() error = %v, want code %q", err, apperr.CodeVerificationNamespaceFailed)
			}
			if credentialCalls != 0 {
				t.Errorf("credential calls = %d, want 0", credentialCalls)
			}
			verificationWorkspaceIntegrationWorkspaceAbsentAssert(t, target, verificationWorkspaceName(profile.ID, scenario.ID))
		})
	}
}

// 外部namespace参照外部キーの検証ワークスペース開始拒否結合検証
func TestVerificationScenarioUseCaseEnterVerificationWorkspaceRejectsExternalForeignKeyIntegration(t *testing.T) {
	targets, err := db.TargetsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range targets {
		t.Run(string(target.Kind), func(t *testing.T) {
			profile, password := verificationWorkspaceIntegrationProfile(t, target)
			seed := verificationWorkspaceIntegrationExternalForeignKeySeed(t, target)
			t.Cleanup(func() { verificationWorkspaceIntegrationExternalForeignKeyCleanup(t, target, seed) })
			stateRepository := repository.NewSQLiteVerificationScenarioRepository(t.TempDir())
			if err := stateRepository.Initialize(context.Background()); err != nil {
				t.Fatalf("Initialize() error = %v", err)
			}
			scenario, err := domain.NewVerificationScenario("scenario-external-foreign-key", "外部参照検証", seed.sourceTable, []byte(`{}`), nil, time.Now().UTC(), time.Now().UTC())
			if err != nil {
				t.Fatalf("NewVerificationScenario() error = %v", err)
			}
			if err := stateRepository.CreateVerificationScenario(context.Background(), profile.ID, scenario); err != nil {
				t.Fatalf("CreateVerificationScenario() error = %v", err)
			}
			workspaceRepository := repository.NewVerificationWorkspaceRepository(verificationWorkspaceIntegrationCredentials{password: password})
			useCase := NewVerificationScenarioUseCase(verificationScenarioProfilesStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID: stringPointer(profile.ID),
			}, stateRepository, workspaceRepository)

			_, err = useCase.EnterVerificationWorkspace(context.Background(), scenario.ID)
			if !apperr.IsCode(err, apperr.CodeVerificationNamespaceFailed) {
				t.Errorf("EnterVerificationWorkspace() error = %v, want code %q", err, apperr.CodeVerificationNamespaceFailed)
			}
			verificationWorkspaceIntegrationSourceRowAssert(t, target, seed.sourceTable)
			verificationWorkspaceIntegrationWorkspaceAbsentAssert(t, target, verificationWorkspaceName(profile.ID, scenario.ID))
		})
	}
}

type verificationWorkspaceIntegrationExternalForeignKeySeedData struct {
	sourceTable       string
	externalNamespace string
	externalTable     string
}

// 外部namespace参照外部キー用seed投入
func verificationWorkspaceIntegrationExternalForeignKeySeed(t *testing.T, target db.Target) verificationWorkspaceIntegrationExternalForeignKeySeedData {
	t.Helper()
	seedID := time.Now().UnixNano()
	seed := verificationWorkspaceIntegrationExternalForeignKeySeedData{
		sourceTable:       fmt.Sprintf("verification_external_child_%d", seedID),
		externalNamespace: fmt.Sprintf("verification_external_%d", seedID),
		externalTable:     fmt.Sprintf("verification_external_parent_%d", seedID),
	}
	database, err := sql.Open(target.DriverName, verificationWorkspaceIntegrationAdminDSN(target))
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer database.Close()

	if target.Kind == db.MySQL {
		if _, err := database.ExecContext(context.Background(), "CREATE DATABASE "+verificationWorkspaceIntegrationQuote(target.Kind, seed.externalNamespace)); err != nil {
			t.Fatalf("external database CREATE error = %v", err)
		}
	}
	if target.Kind == db.Postgres {
		if _, err := database.ExecContext(context.Background(), "CREATE SCHEMA "+verificationWorkspaceIntegrationQuote(target.Kind, seed.externalNamespace)); err != nil {
			t.Fatalf("external schema CREATE error = %v", err)
		}
	}
	externalParent := verificationWorkspaceIntegrationQualifiedName(target.Kind, seed.externalNamespace, seed.externalTable)
	if _, err := database.ExecContext(context.Background(), "CREATE TABLE "+externalParent+" (id BIGINT PRIMARY KEY)"); err != nil {
		t.Fatalf("external parent CREATE error = %v", err)
	}
	sourceChild := verificationWorkspaceIntegrationSourceQualifiedName(t, target, seed.sourceTable)
	if _, err := database.ExecContext(context.Background(), "CREATE TABLE "+sourceChild+" (id BIGINT PRIMARY KEY, parent_id BIGINT NOT NULL, CONSTRAINT "+verificationWorkspaceIntegrationQuote(target.Kind, "fk_"+seed.sourceTable)+" FOREIGN KEY (parent_id) REFERENCES "+externalParent+" (id))"); err != nil {
		t.Fatalf("source child CREATE error = %v", err)
	}
	if _, err := database.ExecContext(context.Background(), "INSERT INTO "+externalParent+" (id) VALUES (1)"); err != nil {
		t.Fatalf("external parent INSERT error = %v", err)
	}
	if _, err := database.ExecContext(context.Background(), "INSERT INTO "+sourceChild+" (id, parent_id) VALUES (1, 1)"); err != nil {
		t.Fatalf("source child INSERT error = %v", err)
	}

	return seed
}

// 外部namespace参照外部キー用seed削除
func verificationWorkspaceIntegrationExternalForeignKeyCleanup(t *testing.T, target db.Target, seed verificationWorkspaceIntegrationExternalForeignKeySeedData) {
	t.Helper()
	database, err := sql.Open(target.DriverName, verificationWorkspaceIntegrationAdminDSN(target))
	if err != nil {
		t.Errorf("cleanup sql.Open() error = %v", err)
		return
	}
	defer database.Close()

	if _, err := database.ExecContext(context.Background(), "DROP TABLE IF EXISTS "+verificationWorkspaceIntegrationSourceQualifiedName(t, target, seed.sourceTable)); err != nil {
		t.Errorf("cleanup source child DROP error = %v", err)
	}
	if target.Kind == db.MySQL {
		if _, err := database.ExecContext(context.Background(), "DROP DATABASE IF EXISTS "+verificationWorkspaceIntegrationQuote(target.Kind, seed.externalNamespace)); err != nil {
			t.Errorf("cleanup external database DROP error = %v", err)
		}

		return
	}
	if _, err := database.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+verificationWorkspaceIntegrationQuote(target.Kind, seed.externalNamespace)+" CASCADE"); err != nil {
		t.Errorf("cleanup external schema DROP error = %v", err)
	}
}

// 外部参照元データ不変検証
func verificationWorkspaceIntegrationSourceRowAssert(t *testing.T, target db.Target, sourceTable string) {
	t.Helper()
	database, err := sql.Open(target.DriverName, target.DSN)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer database.Close()

	var count int
	if err := database.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM "+verificationWorkspaceIntegrationQuote(target.Kind, sourceTable)).Scan(&count); err != nil {
		t.Fatalf("source row count query error = %v", err)
	}
	if count != 1 {
		t.Errorf("source row count = %d, want 1", count)
	}
}

// workspace未作成検証
func verificationWorkspaceIntegrationWorkspaceAbsentAssert(t *testing.T, target db.Target, workspaceName string) {
	t.Helper()
	database, err := sql.Open(target.DriverName, verificationWorkspaceIntegrationAdminDSN(target))
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer database.Close()

	statement := `SELECT EXISTS(SELECT 1 FROM information_schema.schemata WHERE schema_name = ?)`
	if target.Kind == db.Postgres {
		statement = `SELECT EXISTS(SELECT 1 FROM information_schema.schemata WHERE schema_name = $1)`
	}
	var exists bool
	if err := database.QueryRowContext(context.Background(), statement, workspaceName).Scan(&exists); err != nil {
		t.Fatalf("workspace absence query error = %v", err)
	}
	if exists {
		t.Errorf("workspace %q exists = true, want false", workspaceName)
	}
}

// 結合テスト用管理接続先返却
func verificationWorkspaceIntegrationAdminDSN(target db.Target) string {
	if target.Kind == db.MySQL {
		return target.AdminDSN
	}

	return target.DSN
}

// 結合テスト用通常namespace完全識別子
func verificationWorkspaceIntegrationSourceQualifiedName(t *testing.T, target db.Target, tableName string) string {
	t.Helper()
	if target.Kind != db.MySQL {
		return verificationWorkspaceIntegrationQuote(target.Kind, tableName)
	}
	config, err := mysql.ParseDSN(target.DSN)
	if err != nil {
		t.Fatalf("mysql.ParseDSN() error = %v", err)
	}

	return verificationWorkspaceIntegrationQualifiedName(target.Kind, config.DBName, tableName)
}

// 結合テスト用識別子引用
func verificationWorkspaceIntegrationQuote(kind db.Kind, identifier string) string {
	if kind == db.MySQL {
		return "`" + strings.ReplaceAll(identifier, "`", "``") + "`"
	}

	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}

// workspace分離用マーカーデータ作成
func verificationWorkspaceIntegrationMarkerCreate(t *testing.T, target db.Target, workspaceName string) {
	t.Helper()
	dsn := target.DSN
	if target.Kind == db.MySQL {
		dsn = target.AdminDSN
	}
	database, err := sql.Open(target.DriverName, dsn)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer database.Close()

	marker := verificationWorkspaceIntegrationQualifiedName(target.Kind, workspaceName, "workspace_marker")
	if _, err := database.ExecContext(context.Background(), "CREATE TABLE "+marker+" (id INT PRIMARY KEY)"); err != nil {
		t.Fatalf("workspace marker CREATE TABLE error = %v", err)
	}
	if _, err := database.ExecContext(context.Background(), "INSERT INTO "+marker+" (id) VALUES (1)"); err != nil {
		t.Fatalf("workspace marker INSERT error = %v", err)
	}
}

// workspace再利用時のマーカーデータ検証
func verificationWorkspaceIntegrationMarkerAssert(t *testing.T, target db.Target, workspaceName string) {
	t.Helper()
	dsn := target.DSN
	if target.Kind == db.MySQL {
		dsn = target.AdminDSN
	}
	database, err := sql.Open(target.DriverName, dsn)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer database.Close()

	statement := "SELECT COUNT(*) FROM " + verificationWorkspaceIntegrationQualifiedName(target.Kind, workspaceName, "workspace_marker")
	var count int
	if err := database.QueryRowContext(context.Background(), statement).Scan(&count); err != nil {
		t.Fatalf("workspace marker query error = %v", err)
	}
	if count != 1 {
		t.Errorf("workspace marker count = %d, want 1", count)
	}
}

// 別workspaceのマーカー未作成検証
func verificationWorkspaceIntegrationMarkerAbsentAssert(t *testing.T, target db.Target, workspaceName string) {
	t.Helper()
	dsn := target.DSN
	if target.Kind == db.MySQL {
		dsn = target.AdminDSN
	}
	database, err := sql.Open(target.DriverName, dsn)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer database.Close()

	statement := `SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema = ? AND table_name = ?)`
	if target.Kind == db.Postgres {
		statement = `SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2)`
	}
	var exists bool
	if err := database.QueryRowContext(context.Background(), statement, workspaceName, "workspace_marker").Scan(&exists); err != nil {
		t.Fatalf("workspace marker absence query error = %v", err)
	}
	if exists {
		t.Errorf("workspace marker exists = true, want false")
	}
}

// 結合検証用完全識別子
func verificationWorkspaceIntegrationQualifiedName(kind db.Kind, namespace, name string) string {
	quote := func(identifier string) string {
		if kind == db.MySQL {
			return "`" + strings.ReplaceAll(identifier, "`", "``") + "`"
		}

		return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
	}

	return quote(namespace) + "." + quote(name)
}

// 結合テスト用プロファイル生成
func verificationWorkspaceIntegrationProfile(t *testing.T, target db.Target) (domain.Profile, string) {
	t.Helper()
	if target.Kind == db.MySQL {
		adminConfig, err := mysql.ParseDSN(target.AdminDSN)
		if err != nil {
			t.Fatalf("mysql.ParseDSN() error = %v", err)
		}
		targetConfig, err := mysql.ParseDSN(target.DSN)
		if err != nil {
			t.Fatalf("mysql.ParseDSN() error = %v", err)
		}
		host, port := verificationWorkspaceIntegrationAddress(t, adminConfig.Addr)
		profile, err := domain.NewProfile("usecase-integration-mysql", "integration", domain.DBTypeMySQL, host, port, targetConfig.DBName, "", adminConfig.User)
		if err != nil {
			t.Fatalf("NewProfile() error = %v", err)
		}

		return profile, adminConfig.Passwd
	}
	connectionURL, err := url.Parse(target.DSN)
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}
	host, port := verificationWorkspaceIntegrationAddress(t, connectionURL.Host)
	password, _ := connectionURL.User.Password()
	profile, err := domain.NewProfile("usecase-integration-postgres", "integration", domain.DBTypePostgres, host, port, connectionURL.Path[1:], "public", connectionURL.User.Username())
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}

	return profile, password
}

// 結合テスト用接続先分解
func verificationWorkspaceIntegrationAddress(t *testing.T, address string) (string, int) {
	t.Helper()
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatalf("net.SplitHostPort() error = %v", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("strconv.Atoi() error = %v", err)
	}

	return host, port
}

// 結合テスト用workspace存在確認
func verificationWorkspaceIntegrationExists(t *testing.T, target db.Target, workspaceName string) {
	t.Helper()
	dsn := target.DSN
	if target.Kind == db.MySQL {
		dsn = target.AdminDSN
	}
	database, err := sql.Open(target.DriverName, dsn)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer database.Close()

	var exists bool
	statement := `SELECT EXISTS(SELECT 1 FROM information_schema.schemata WHERE schema_name = ?)`
	if target.Kind == db.Postgres {
		statement = `SELECT EXISTS(SELECT 1 FROM information_schema.schemata WHERE schema_name = $1)`
	}
	if err := database.QueryRowContext(context.Background(), statement, workspaceName).Scan(&exists); err != nil {
		t.Fatalf("workspace existence query error = %v", err)
	}
	if !exists {
		t.Errorf("workspace %q exists = false, want true", fmt.Sprint(workspaceName))
	}
}
