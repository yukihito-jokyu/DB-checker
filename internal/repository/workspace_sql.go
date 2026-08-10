package repository

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/yukihito-jokyu/DB-checker/internal/domain"
)

const (
	workspaceSQLMaxRows  = 1000
	workspaceSQLMaxBytes = 4 * 1024 * 1024
)

// ワークスペースSQLリポジトリ
type WorkspaceSQLRepository struct {
	application workspaceSQLApplication
	state       workspaceSQLState
}

type workspaceSQLApplication interface {
	LoadProfiles() ([]domain.Profile, *string, error)
	GetCredential(string) (string, bool, error)
	ExecuteWorkspaceSQL(context.Context, domain.Profile, string, string, string, domain.WorkspaceSQLKind) (domain.WorkspaceSQLResult, error)
	ExplainWorkspaceSQL(context.Context, domain.Profile, string, string, string) (string, error)
}

// 検証実行リポジトリ
type VerificationRunExecutionRepository struct{ application workspaceSQLApplication }

// 検証実行リポジトリ生成
func NewVerificationRunExecutionRepository(application workspaceSQLApplication) *VerificationRunExecutionRepository {
	return &VerificationRunExecutionRepository{application: application}
}

// 資格情報取得
func (r *VerificationRunExecutionRepository) GetCredential(profileID string) (string, bool, error) {
	return r.application.GetCredential(profileID)
}

// スキーマ取得
func (r *VerificationRunExecutionRepository) InspectSchema(ctx context.Context, profile domain.Profile, credential string) (domain.Schema, error) {
	inspector, ok := r.application.(interface {
		InspectSchema(context.Context, domain.Profile, string) (domain.Schema, error)
	})
	if !ok {
		return domain.Schema{}, errors.New("schema inspection is unavailable")
	}

	return inspector.InspectSchema(ctx, profile, credential)
}

// 検証SQL実行
func (r *VerificationRunExecutionRepository) ExecuteWorkspaceSQL(ctx context.Context, profile domain.Profile, credential, workspace, query string, kind domain.WorkspaceSQLKind) (domain.WorkspaceSQLResult, error) {
	return r.application.ExecuteWorkspaceSQL(ctx, profile, credential, workspace, query, kind)
}

// 検証計画取得
func (r *VerificationRunExecutionRepository) ExplainWorkspaceSQL(ctx context.Context, profile domain.Profile, credential, workspace, query string) (string, error) {
	return r.application.ExplainWorkspaceSQL(ctx, profile, credential, workspace, query)
}

type workspaceSQLState interface {
	GetCurrentVerificationWorkspace(context.Context, string) (string, bool, error)
	GetVerificationWorkspace(context.Context, string, string) (string, string, bool, error)
}

type workspaceSQLRows interface {
	Columns() ([]string, error)
	Next() bool
	Scan(...any) error
	Err() error
}

// ワークスペースSQLリポジトリ生成
func NewWorkspaceSQLRepository(application workspaceSQLApplication, state workspaceSQLState) *WorkspaceSQLRepository {
	return &WorkspaceSQLRepository{application: application, state: state}
}

// 接続プロファイル取得
func (r *WorkspaceSQLRepository) LoadProfiles() ([]domain.Profile, *string, error) {
	return r.application.LoadProfiles()
}

// 資格情報取得
func (r *WorkspaceSQLRepository) GetCredential(profileID string) (string, bool, error) {
	return r.application.GetCredential(profileID)
}

// 現在ワークスペース取得
func (r *WorkspaceSQLRepository) GetCurrentVerificationWorkspace(ctx context.Context, profileID string) (string, bool, error) {
	return r.state.GetCurrentVerificationWorkspace(ctx, profileID)
}

// ワークスペース状態取得
func (r *WorkspaceSQLRepository) GetVerificationWorkspace(ctx context.Context, profileID, scenarioID string) (string, string, bool, error) {
	return r.state.GetVerificationWorkspace(ctx, profileID, scenarioID)
}

// ワークスペースSQL実行委譲
func (r *WorkspaceSQLRepository) ExecuteWorkspaceSQL(ctx context.Context, profile domain.Profile, credential, workspaceName, query string, kind domain.WorkspaceSQLKind) (domain.WorkspaceSQLResult, error) {
	return r.application.ExecuteWorkspaceSQL(ctx, profile, credential, workspaceName, query, kind)
}

// ワークスペース実行計画取得委譲
func (r *WorkspaceSQLRepository) ExplainWorkspaceSQL(ctx context.Context, profile domain.Profile, credential, workspaceName, query string) (string, error) {
	return r.application.ExplainWorkspaceSQL(ctx, profile, credential, workspaceName, query)
}

// ワークスペースSQL実行
func (r *AppRepository) ExecuteWorkspaceSQL(ctx context.Context, profile domain.Profile, credential, workspaceName, query string, kind domain.WorkspaceSQLKind) (domain.WorkspaceSQLResult, error) {
	if !domain.IsLocalDatabaseHost(profile.Host) {
		return domain.WorkspaceSQLResult{}, domain.ErrLocalDatabaseRequired
	}
	target := profile
	if workspaceName != "" && profile.DBType == domain.DBTypeMySQL {
		target.Database = workspaceName
	}
	driver, dsn := connectionDSN(target, credential)
	database, err := openDatabase(driver, dsn)
	if err != nil {
		return domain.WorkspaceSQLResult{}, err
	}
	defer database.Close()
	connection, err := database.Conn(ctx)
	if err != nil {
		return domain.WorkspaceSQLResult{}, err
	}
	defer connection.Close()
	if profile.DBType == domain.DBTypePostgres {
		schema := profile.Schema
		if workspaceName != "" {
			schema = workspaceName
		}
		if _, err := connection.ExecContext(ctx, "SET search_path TO "+quoteVerificationIdentifier(profile.DBType, schema)); err != nil {
			return domain.WorkspaceSQLResult{}, err
		}
	}
	started := time.Now()
	if kind != domain.WorkspaceSQLSelect {
		result, err := connection.ExecContext(ctx, query)
		if err != nil {
			return domain.WorkspaceSQLResult{}, err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return domain.WorkspaceSQLResult{}, err
		}

		return domain.WorkspaceSQLResult{Columns: []string{}, Rows: [][]any{}, AffectedRows: affected, ElapsedMS: time.Since(started).Milliseconds()}, nil
	}
	rows, err := connection.QueryContext(ctx, query)
	if err != nil {
		return domain.WorkspaceSQLResult{}, err
	}
	defer rows.Close()
	result, err := collectWorkspaceSQLRows(rows)
	if err != nil {
		return domain.WorkspaceSQLResult{}, err
	}
	if err := rows.Err(); err != nil {
		return domain.WorkspaceSQLResult{}, err
	}

	result.ElapsedMS = time.Since(started).Milliseconds()

	return result, nil
}

// ワークスペース実行計画取得
func (r *AppRepository) ExplainWorkspaceSQL(ctx context.Context, profile domain.Profile, credential, workspaceName, query string) (string, error) {
	if !domain.IsLocalDatabaseHost(profile.Host) {
		return "", domain.ErrLocalDatabaseRequired
	}
	target := profile
	if workspaceName != "" && profile.DBType == domain.DBTypeMySQL {
		target.Database = workspaceName
	}
	driver, dsn := connectionDSN(target, credential)
	database, err := openDatabase(driver, dsn)
	if err != nil {
		return "", err
	}
	defer database.Close()
	connection, err := database.Conn(ctx)
	if err != nil {
		return "", err
	}
	defer connection.Close()
	if profile.DBType == domain.DBTypePostgres {
		schema := profile.Schema
		if workspaceName != "" {
			schema = workspaceName
		}
		if _, err := connection.ExecContext(ctx, "SET search_path TO "+quoteVerificationIdentifier(profile.DBType, schema)); err != nil {
			return "", err
		}

		return loadWorkspaceExecutionPlan(ctx, connection, "EXPLAIN (FORMAT JSON) "+query)
	}

	return loadWorkspaceExecutionPlan(ctx, connection, "EXPLAIN FORMAT=JSON "+query)
}

// 実行計画本文取得
func loadWorkspaceExecutionPlan(ctx context.Context, connection *sql.Conn, query string) (string, error) {
	var rawPlan string
	if err := connection.QueryRowContext(ctx, query).Scan(&rawPlan); err != nil {
		return "", err
	}

	return rawPlan, nil
}

// ワークスペースSQL行収集
func collectWorkspaceSQLRows(rows workspaceSQLRows) (domain.WorkspaceSQLResult, error) {
	columns, err := rows.Columns()
	if err != nil {
		return domain.WorkspaceSQLResult{}, err
	}
	values := make([][]any, 0)
	bytes := 0
	truncated := false
	for rows.Next() {
		if len(values) == workspaceSQLMaxRows {
			truncated = true

			break
		}
		cells := make([]any, len(columns))
		scan := make([]any, len(columns))
		for index := range cells {
			scan[index] = &cells[index]
		}
		if err := rows.Scan(scan...); err != nil {
			return domain.WorkspaceSQLResult{}, err
		}
		cells = normalizeWorkspaceSQLCells(cells)
		encoded, err := json.Marshal(cells)
		if err != nil {
			return domain.WorkspaceSQLResult{}, err
		}
		if bytes+len(encoded) > workspaceSQLMaxBytes {
			truncated = true

			break
		}
		bytes += len(encoded)
		values = append(values, cells)
	}
	if err := rows.Err(); err != nil {
		return domain.WorkspaceSQLResult{}, err
	}

	return domain.WorkspaceSQLResult{Columns: columns, Rows: values, Truncated: truncated}, nil
}

// ワークスペースSQLセル値正規化
func normalizeWorkspaceSQLCells(cells []any) []any {
	for index, cell := range cells {
		bytes, ok := cell.([]byte)
		if !ok {
			continue
		}
		cells[index] = map[string]string{
			"encoding": "base64",
			"data":     base64.StdEncoding.EncodeToString(bytes),
		}
	}

	return cells
}
