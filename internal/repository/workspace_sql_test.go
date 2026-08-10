package repository

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/DB-checker/internal/domain"
)

type workspaceSQLApplicationStub struct {
	profiles          []domain.Profile
	activeID          *string
	credential        string
	credentialFound   bool
	executeResult     domain.WorkspaceSQLResult
	loadCalls         int
	credentialID      string
	executeContext    context.Context
	executeProfile    domain.Profile
	executeCredential string
	executeWorkspace  string
	executeQuery      string
	executeKind       domain.WorkspaceSQLKind
	explainPlan       string
	schema            domain.Schema
	inspectErr        error
}

// 接続プロファイル読込再現
func (s *workspaceSQLApplicationStub) LoadProfiles() ([]domain.Profile, *string, error) {
	s.loadCalls++

	return s.profiles, s.activeID, nil
}

// 資格情報取得再現
func (s *workspaceSQLApplicationStub) GetCredential(profileID string) (string, bool, error) {
	s.credentialID = profileID

	return s.credential, s.credentialFound, nil
}

// SQL実行再現
func (s *workspaceSQLApplicationStub) ExecuteWorkspaceSQL(ctx context.Context, profile domain.Profile, credential, workspaceName, query string, kind domain.WorkspaceSQLKind) (domain.WorkspaceSQLResult, error) {
	s.executeContext = ctx
	s.executeProfile = profile
	s.executeCredential = credential
	s.executeWorkspace = workspaceName
	s.executeQuery = query
	s.executeKind = kind

	return s.executeResult, nil
}

// 実行計画取得再現
func (s *workspaceSQLApplicationStub) ExplainWorkspaceSQL(ctx context.Context, profile domain.Profile, credential, workspaceName, query string) (string, error) {
	s.executeContext = ctx
	s.executeProfile = profile
	s.executeCredential = credential
	s.executeWorkspace = workspaceName
	s.executeQuery = query

	return s.explainPlan, nil
}

// スキーマ取得再現
func (s *workspaceSQLApplicationStub) InspectSchema(context.Context, domain.Profile, string) (domain.Schema, error) {
	return s.schema, s.inspectErr
}

type workspaceSQLStateStub struct {
	currentContext  context.Context
	currentProfile  string
	workspaceCtx    context.Context
	workspaceUserID string
	workspaceID     string
}

// 検証実行リポジトリ委譲
func TestVerificationRunExecutionRepositoryDelegates(t *testing.T) {
	profile := domain.Profile{
		ID: "profile-1",
	}
	application := &workspaceSQLApplicationStub{
		credential:      "secret",
		credentialFound: true,
		executeResult: domain.WorkspaceSQLResult{
			AffectedRows: 2,
		},
		explainPlan: "plan",
		schema: domain.Schema{
			Tables: []domain.Table{},
		},
	}
	repository := NewVerificationRunExecutionRepository(application)
	ctx := context.Background()

	credential, found, err := repository.GetCredential(profile.ID)
	if err != nil {
		t.Fatalf("GetCredential() error = %v, want nil", err)
	}
	if !found {
		t.Fatal("GetCredential() found = false, want true")
	}
	if credential != "secret" {
		t.Errorf("GetCredential() = %q, want %q", credential, "secret")
	}

	schema, err := repository.InspectSchema(ctx, profile, credential)
	if err != nil {
		t.Fatalf("InspectSchema() error = %v, want nil", err)
	}
	if !reflect.DeepEqual(schema, application.schema) {
		t.Errorf("InspectSchema() = %#v, want %#v", schema, application.schema)
	}

	result, err := repository.ExecuteWorkspaceSQL(ctx, profile, credential, "workspace", "SELECT 1", domain.WorkspaceSQLSelect)
	if err != nil {
		t.Fatalf("ExecuteWorkspaceSQL() error = %v, want nil", err)
	}
	if !reflect.DeepEqual(result, application.executeResult) {
		t.Errorf("ExecuteWorkspaceSQL() = %#v, want %#v", result, application.executeResult)
	}

	plan, err := repository.ExplainWorkspaceSQL(ctx, profile, credential, "workspace", "SELECT 1")
	if err != nil {
		t.Fatalf("ExplainWorkspaceSQL() error = %v, want nil", err)
	}
	if plan != "plan" {
		t.Errorf("ExplainWorkspaceSQL() = %q, want %q", plan, "plan")
	}
}

// 検証実行スキーマ取得未対応
func TestVerificationRunExecutionRepositoryInspectSchemaUnavailable(t *testing.T) {
	repository := NewVerificationRunExecutionRepository(nil)
	_, err := repository.InspectSchema(context.Background(), domain.Profile{}, "secret")
	if err == nil {
		t.Fatal("InspectSchema() error = nil, want error")
	}
}

// 現在ワークスペース取得再現
func (s *workspaceSQLStateStub) GetCurrentVerificationWorkspace(ctx context.Context, profileID string) (string, bool, error) {
	s.currentContext = ctx
	s.currentProfile = profileID

	return "workspace-current", true, nil
}

// ワークスペース状態取得再現
func (s *workspaceSQLStateStub) GetVerificationWorkspace(ctx context.Context, profileID, scenarioID string) (string, string, bool, error) {
	s.workspaceCtx = ctx
	s.workspaceUserID = profileID
	s.workspaceID = scenarioID

	return "workspace-scenario", "ready", true, nil
}

// ワークスペースSQLリポジトリ委譲
func TestWorkspaceSQLRepositoryDelegates(t *testing.T) {
	activeID := "profile-1"
	profile := domain.Profile{
		ID:   "profile-1",
		Host: "127.0.0.1",
	}
	application := &workspaceSQLApplicationStub{
		profiles:        []domain.Profile{profile},
		activeID:        &activeID,
		credential:      "secret",
		credentialFound: true,
		executeResult: domain.WorkspaceSQLResult{
			AffectedRows: 2,
		},
		explainPlan: `{"query_block":{"table":{"table_name":"users"}}}`,
	}
	state := &workspaceSQLStateStub{}
	repository := NewWorkspaceSQLRepository(application, state)
	ctx := context.Background()
	tests := []struct {
		name string
		call func()
	}{
		{
			name: "接続プロファイル取得を委譲する",
			call: func() {
				profiles, gotActiveID, err := repository.LoadProfiles()
				if err != nil {
					t.Errorf("LoadProfiles() error = %v, want nil", err)
				}
				if !reflect.DeepEqual(profiles, application.profiles) {
					t.Errorf("LoadProfiles() profiles = %#v, want %#v", profiles, application.profiles)
				}
				if gotActiveID == nil || *gotActiveID != activeID {
					t.Errorf("LoadProfiles() activeID = %#v, want %q", gotActiveID, activeID)
				}
			},
		},
		{
			name: "資格情報取得を委譲する",
			call: func() {
				credential, found, err := repository.GetCredential("profile-1")
				if err != nil {
					t.Errorf("GetCredential() error = %v, want nil", err)
				}
				if !found {
					t.Error("GetCredential() found = false, want true")
				}
				if credential != "secret" {
					t.Errorf("GetCredential() credential = %q, want %q", credential, "secret")
				}
				if application.credentialID != "profile-1" {
					t.Errorf("credential profile ID = %q, want %q", application.credentialID, "profile-1")
				}
			},
		},
		{
			name: "現在ワークスペース取得を委譲する",
			call: func() {
				workspace, found, err := repository.GetCurrentVerificationWorkspace(ctx, "profile-1")
				if err != nil {
					t.Errorf("GetCurrentVerificationWorkspace() error = %v, want nil", err)
				}
				if workspace != "workspace-current" || !found {
					t.Errorf("GetCurrentVerificationWorkspace() = (%q, %v), want (%q, true)", workspace, found, "workspace-current")
				}
				if state.currentContext != ctx || state.currentProfile != "profile-1" {
					t.Errorf("current arguments = (%v, %q), want (%v, %q)", state.currentContext, state.currentProfile, ctx, "profile-1")
				}
			},
		},
		{
			name: "ワークスペース状態取得を委譲する",
			call: func() {
				workspace, status, found, err := repository.GetVerificationWorkspace(ctx, "profile-1", "scenario-1")
				if err != nil {
					t.Errorf("GetVerificationWorkspace() error = %v, want nil", err)
				}
				if workspace != "workspace-scenario" || status != "ready" || !found {
					t.Errorf("GetVerificationWorkspace() = (%q, %q, %v), want (%q, %q, true)", workspace, status, found, "workspace-scenario", "ready")
				}
				if state.workspaceCtx != ctx || state.workspaceUserID != "profile-1" || state.workspaceID != "scenario-1" {
					t.Errorf("workspace arguments = (%v, %q, %q), want (%v, %q, %q)", state.workspaceCtx, state.workspaceUserID, state.workspaceID, ctx, "profile-1", "scenario-1")
				}
			},
		},
		{
			name: "SQL実行を委譲する",
			call: func() {
				result, err := repository.ExecuteWorkspaceSQL(ctx, profile, "secret", "workspace-1", "SELECT 1", domain.WorkspaceSQLSelect)
				if err != nil {
					t.Errorf("ExecuteWorkspaceSQL() error = %v, want nil", err)
				}
				if result.AffectedRows != 2 {
					t.Errorf("ExecuteWorkspaceSQL() AffectedRows = %d, want 2", result.AffectedRows)
				}
				if application.executeContext != ctx || application.executeProfile != profile || application.executeCredential != "secret" || application.executeWorkspace != "workspace-1" || application.executeQuery != "SELECT 1" || application.executeKind != domain.WorkspaceSQLSelect {
					t.Errorf("execute arguments = (%v, %#v, %q, %q, %q, %q), want (%v, %#v, %q, %q, %q, %q)", application.executeContext, application.executeProfile, application.executeCredential, application.executeWorkspace, application.executeQuery, application.executeKind, ctx, profile, "secret", "workspace-1", "SELECT 1", domain.WorkspaceSQLSelect)
				}
			},
		},
		{
			name: "実行計画取得を委譲する",
			call: func() {
				plan, err := repository.ExplainWorkspaceSQL(ctx, profile, "secret", "workspace-1", "SELECT 1")
				if err != nil {
					t.Errorf("ExplainWorkspaceSQL() error = %v, want nil", err)
				}
				if got := plan; got != application.explainPlan {
					t.Errorf("ExplainWorkspaceSQL() = %q, want %q", got, application.explainPlan)
				}
				if application.executeContext != ctx || application.executeProfile != profile || application.executeCredential != "secret" || application.executeWorkspace != "workspace-1" || application.executeQuery != "SELECT 1" {
					t.Errorf("explain arguments = (%v, %#v, %q, %q, %q), want (%v, %#v, %q, %q, %q)", application.executeContext, application.executeProfile, application.executeCredential, application.executeWorkspace, application.executeQuery, ctx, profile, "secret", "workspace-1", "SELECT 1")
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.call()
		})
	}
}

// ワークスペースSQLセル値正規化
func TestNormalizeWorkspaceSQLCells(t *testing.T) {
	tests := []struct {
		name  string
		cells []any
		want  []any
	}{
		{
			name: "バイト列をbase64表現へ変換する",
			cells: []any{
				[]byte("hello"),
			},
			want: []any{
				map[string]string{
					"encoding": "base64",
					"data":     "aGVsbG8=",
				},
			},
		},
		{
			name: "JSON互換値を維持する",
			cells: []any{
				"hello",
				nil,
				int64(1),
			},
			want: []any{
				"hello",
				nil,
				int64(1),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizeWorkspaceSQLCells(tt.cells)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("normalizeWorkspaceSQLCells() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

type workspaceSQLRowsStub struct {
	columns    []string
	columnsErr error
	next       bool
	scanErr    error
	err        error
}

// 列名取得再現
func (s workspaceSQLRowsStub) Columns() ([]string, error) { return s.columns, s.columnsErr }

// 次行有無再現
func (s workspaceSQLRowsStub) Next() bool { return s.next }

// 行読込再現
func (s workspaceSQLRowsStub) Scan(...any) error { return s.scanErr }

// 行読込結果再現
func (s workspaceSQLRowsStub) Err() error { return s.err }

// ワークスペースSQL行収集失敗
func TestCollectWorkspaceSQLRowsErrors(t *testing.T) {
	columnsErr := errors.New("columns failed")
	scanErr := errors.New("scan failed")
	tests := []struct {
		name string
		rows workspaceSQLRows
		want error
	}{
		{
			name: "列名取得失敗を返す",
			rows: workspaceSQLRowsStub{
				columnsErr: columnsErr,
			},
			want: columnsErr,
		},
		{
			name: "行読込失敗を返す",
			rows: workspaceSQLRowsStub{
				columns: []string{"value"},
				next:    true,
				scanErr: scanErr,
			},
			want: scanErr,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := collectWorkspaceSQLRows(tt.rows)
			if !errors.Is(err, tt.want) {
				t.Errorf("collectWorkspaceSQLRows() error = %v, want %v", err, tt.want)
			}
		})
	}
}

// ワークスペースSQL結果上限
func TestAppRepositoryExecuteWorkspaceSQLLimits(t *testing.T) {
	profile := connectionTestProfile(t, domain.DBTypeMySQL)
	profile.Host = "127.0.0.1"
	originalOpenDatabase := openDatabase
	t.Cleanup(func() { openDatabase = originalOpenDatabase })
	tests := []struct {
		name       string
		values     [][]driver.Value
		wantRows   int
		wantCutoff bool
	}{
		{
			name: "1001行を1000行で打ち切る",
			values: func() [][]driver.Value {
				values := make([][]driver.Value, workspaceSQLMaxRows+1)
				for index := range values {
					values[index] = []driver.Value{int64(index)}
				}

				return values
			}(),
			wantRows:   workspaceSQLMaxRows,
			wantCutoff: true,
		},
		{
			name: "4MiB超の行を返却せず打ち切る",
			values: [][]driver.Value{
				{strings.Repeat("x", workspaceSQLMaxBytes)},
			},
			wantRows:   0,
			wantCutoff: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database, scenario := newInspectionTestDatabase(t, []inspectionTestResponse{
				{
					query:   "SELECT value FROM items",
					columns: []string{"value"},
					values:  tt.values,
					errorAt: -1,
				},
			})
			openDatabase = func(string, string) (*sql.DB, error) { return database, nil }

			result, err := NewAppRepository(nil).ExecuteWorkspaceSQL(context.Background(), profile, "secret", "", "SELECT value FROM items", domain.WorkspaceSQLSelect)
			if err != nil {
				t.Fatalf("ExecuteWorkspaceSQL() error = %v", err)
			}
			if got := len(result.Rows); got != tt.wantRows {
				t.Errorf("row count = %d, want %d", got, tt.wantRows)
			}
			if got := result.Truncated; got != tt.wantCutoff {
				t.Errorf("Truncated = %v, want %v", got, tt.wantCutoff)
			}
			assertInspectionQueriesConsumed(t, scenario)
		})
	}
}

// ワークスペースSQL実行失敗と更新結果
func TestAppRepositoryExecuteWorkspaceSQLBranches(t *testing.T) {
	profile := connectionTestProfile(t, domain.DBTypeMySQL)
	profile.Host = "127.0.0.1"
	originalOpenDatabase := openDatabase
	t.Cleanup(func() { openDatabase = originalOpenDatabase })
	tests := []struct {
		name      string
		profile   domain.Profile
		workspace string
		kind      domain.WorkspaceSQLKind
		query     string
		responses []inspectionTestResponse
		openErr   error
		cancel    bool
		wantErr   bool
		wantRows  int
		wantCount int64
	}{
		{
			name:    "リモート接続先を拒否する",
			profile: domain.Profile{Host: "192.0.2.1"},
			kind:    domain.WorkspaceSQLSelect,
			query:   "SELECT 1",
			wantErr: true,
		},
		{
			name:    "DBオープン失敗を返す",
			profile: profile,
			kind:    domain.WorkspaceSQLSelect,
			query:   "SELECT 1",
			openErr: errors.New("open failed"),
			wantErr: true,
		},
		{
			name:    "接続取得失敗を返す",
			profile: profile,
			kind:    domain.WorkspaceSQLSelect,
			query:   "SELECT 1",
			cancel:  true,
			wantErr: true,
		},
		{
			name:      "MySQL検証workspaceへ更新する",
			profile:   profile,
			workspace: "verification_case",
			kind:      domain.WorkspaceSQLUpdate,
			query:     "UPDATE users SET name = 'x'",
			responses: []inspectionTestResponse{{
				query:        "UPDATE users SET name = 'x'",
				execAffected: 2,
			}},
			wantCount: 2,
		},
		{
			name:    "更新実行失敗を返す",
			profile: profile,
			kind:    domain.WorkspaceSQLDelete,
			query:   "DELETE FROM users",
			responses: []inspectionTestResponse{{
				query: "DELETE FROM users",
				err:   errors.New("exec failed"),
			}},
			wantErr: true,
		},
		{
			name:    "更新件数取得失敗を返す",
			profile: profile,
			kind:    domain.WorkspaceSQLInsert,
			query:   "INSERT INTO users (id) VALUES (1)",
			responses: []inspectionTestResponse{{
				query:           "INSERT INTO users (id) VALUES (1)",
				rowsAffectedErr: errors.New("count failed"),
			}},
			wantErr: true,
		},
		{
			name:    "問い合わせ実行失敗を返す",
			profile: profile,
			kind:    domain.WorkspaceSQLSelect,
			query:   "SELECT value FROM items",
			responses: []inspectionTestResponse{{
				query: "SELECT value FROM items",
				err:   errors.New("query failed"),
			}},
			wantErr: true,
		},
		{
			name:    "JSON化できない値を返す",
			profile: profile,
			kind:    domain.WorkspaceSQLSelect,
			query:   "SELECT value FROM items",
			responses: []inspectionTestResponse{{
				query:   "SELECT value FROM items",
				columns: []string{"value"},
				values:  [][]driver.Value{{math.Inf(1)}},
				errorAt: -1,
			}},
			wantErr: true,
		},
		{
			name:    "行読込失敗を返す",
			profile: profile,
			kind:    domain.WorkspaceSQLSelect,
			query:   "SELECT value FROM items",
			responses: []inspectionTestResponse{{
				query:   "SELECT value FROM items",
				columns: []string{"value"},
				rowErr:  errors.New("rows failed"),
				errorAt: 0,
			}},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.openErr != nil {
				openDatabase = func(string, string) (*sql.DB, error) { return nil, tt.openErr }
			} else {
				database, scenario := newInspectionTestDatabase(t, tt.responses)
				openDatabase = func(string, string) (*sql.DB, error) { return database, nil }
				if tt.wantErr && !tt.cancel && tt.profile.Host != "192.0.2.1" {
					t.Cleanup(func() { assertInspectionQueriesConsumed(t, scenario) })
				}
			}
			ctx := context.Background()
			if tt.cancel {
				canceled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = canceled
			}

			result, err := NewAppRepository(nil).ExecuteWorkspaceSQL(ctx, tt.profile, "secret", tt.workspace, tt.query, tt.kind)
			if gotErr := err != nil; gotErr != tt.wantErr {
				t.Fatalf("ExecuteWorkspaceSQL() error = %v, want error %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if got := len(result.Rows); got != tt.wantRows {
				t.Errorf("row count = %d, want %d", got, tt.wantRows)
			}
			if result.AffectedRows != tt.wantCount {
				t.Errorf("AffectedRows = %d, want %d", result.AffectedRows, tt.wantCount)
			}
		})
	}
}

// PostgreSQL検索パス設定
func TestAppRepositoryExecuteWorkspaceSQLPostgresSearchPath(t *testing.T) {
	profile := connectionTestProfile(t, domain.DBTypePostgres)
	profile.Host = "127.0.0.1"
	originalOpenDatabase := openDatabase
	t.Cleanup(func() { openDatabase = originalOpenDatabase })
	tests := []struct {
		name      string
		responses []inspectionTestResponse
		wantErr   bool
	}{
		{
			name: "検索パス設定後に問い合わせる",
			responses: []inspectionTestResponse{
				{query: "SET search_path TO \"verification_case\""},
				{
					query:   "SELECT value FROM items",
					columns: []string{"value"},
					values:  [][]driver.Value{{"value"}},
					errorAt: -1,
				},
			},
		},
		{
			name: "検索パス設定失敗を返す",
			responses: []inspectionTestResponse{{
				query: "SET search_path TO \"verification_case\"",
				err:   errors.New("search path failed"),
			}},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database, scenario := newInspectionTestDatabase(t, tt.responses)
			openDatabase = func(string, string) (*sql.DB, error) { return database, nil }

			_, err := NewAppRepository(nil).ExecuteWorkspaceSQL(context.Background(), profile, "secret", "verification_case", "SELECT value FROM items", domain.WorkspaceSQLSelect)
			if gotErr := err != nil; gotErr != tt.wantErr {
				t.Fatalf("ExecuteWorkspaceSQL() error = %v, want error %v", err, tt.wantErr)
			}
			assertInspectionQueriesConsumed(t, scenario)
		})
	}
}

// ワークスペース実行計画取得
func TestAppRepositoryExplainWorkspaceSQL(t *testing.T) {
	mysqlProfile := connectionTestProfile(t, domain.DBTypeMySQL)
	mysqlProfile.Host = "127.0.0.1"
	postgresProfile := connectionTestProfile(t, domain.DBTypePostgres)
	postgresProfile.Host = "127.0.0.1"
	originalOpenDatabase := openDatabase
	t.Cleanup(func() { openDatabase = originalOpenDatabase })
	tests := []struct {
		name      string
		profile   domain.Profile
		workspace string
		query     string
		responses []inspectionTestResponse
		openErr   error
		cancel    bool
		wantPlan  string
		wantErr   bool
	}{
		{
			name: "リモート接続先を拒否する",
			profile: domain.Profile{
				Host: "192.0.2.1",
			},
			query:   "SELECT 1",
			wantErr: true,
		},
		{
			name:    "DBオープン失敗を返す",
			profile: mysqlProfile,
			query:   "SELECT 1",
			openErr: errors.New("open failed"),
			wantErr: true,
		},
		{
			name:    "接続取得失敗を返す",
			profile: mysqlProfile,
			query:   "SELECT 1",
			cancel:  true,
			wantErr: true,
		},
		{
			name:      "MySQLの検証ワークスペース計画を取得する",
			profile:   mysqlProfile,
			workspace: "verification_case",
			query:     "SELECT 1",
			responses: []inspectionTestResponse{{
				query:   "EXPLAIN FORMAT=JSON SELECT 1",
				columns: []string{"EXPLAIN"},
				values:  [][]driver.Value{{`{"query_block":{"message":"No tables used"}}`}},
				errorAt: -1,
			}},
			wantPlan: `{"query_block":{"message":"No tables used"}}`,
		},
		{
			name:    "MySQLの計画取得失敗を返す",
			profile: mysqlProfile,
			query:   "SELECT 1",
			responses: []inspectionTestResponse{{
				query: "EXPLAIN FORMAT=JSON SELECT 1",
				err:   errors.New("query failed"),
			}},
			wantErr: true,
		},
		{
			name:      "PostgreSQLの検索パス設定後に計画を取得する",
			profile:   postgresProfile,
			workspace: "verification_case",
			query:     "SELECT 1",
			responses: []inspectionTestResponse{
				{query: "SET search_path TO \"verification_case\""},
				{
					query:   "EXPLAIN (FORMAT JSON) SELECT 1",
					columns: []string{"QUERY PLAN"},
					values:  [][]driver.Value{{`[{"Plan":{"Node Type":"Result"}}]`}},
					errorAt: -1,
				},
			},
			wantPlan: `[{"Plan":{"Node Type":"Result"}}]`,
		},
		{
			name:      "PostgreSQLの検索パス設定失敗を返す",
			profile:   postgresProfile,
			workspace: "verification_case",
			query:     "SELECT 1",
			responses: []inspectionTestResponse{{
				query: "SET search_path TO \"verification_case\"",
				err:   errors.New("search path failed"),
			}},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var scenario *inspectionTestScenario
			if tt.openErr != nil {
				openDatabase = func(string, string) (*sql.DB, error) { return nil, tt.openErr }
			} else {
				database, testScenario := newInspectionTestDatabase(t, tt.responses)
				scenario = testScenario
				openDatabase = func(string, string) (*sql.DB, error) { return database, nil }
			}
			ctx := context.Background()
			if tt.cancel {
				canceled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = canceled
			}

			plan, err := NewAppRepository(nil).ExplainWorkspaceSQL(ctx, tt.profile, "secret", tt.workspace, tt.query)
			if gotErr := err != nil; gotErr != tt.wantErr {
				t.Fatalf("ExplainWorkspaceSQL() error = %v, want error %v", err, tt.wantErr)
			}
			if !tt.wantErr {
				if got := plan; got != tt.wantPlan {
					t.Errorf("ExplainWorkspaceSQL() = %q, want %q", got, tt.wantPlan)
				}
			}
			if scenario != nil {
				assertInspectionQueriesConsumed(t, scenario)
			}
		})
	}
}
