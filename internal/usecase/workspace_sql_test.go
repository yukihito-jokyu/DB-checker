package usecase

import (
	"context"
	"errors"
	"testing"

	"github.com/yukihito-jokyu/DB-checker/internal/domain"
	apperr "github.com/yukihito-jokyu/DB-checker/internal/errors"
)

type workspaceSQLRepositoryStub struct {
	profiles      []domain.Profile
	activeID      *string
	profilesErr   error
	credential    string
	currentID     string
	currentActive bool
	state         string
	name          string
	executedName  string
	credentialOK  bool
	credentialErr error
	currentErr    error
	stateExists   bool
	stateErr      error
	executeErr    error
	explainPlan   string
	explainErr    error
}

// 接続プロファイル取得
func (s *workspaceSQLRepositoryStub) LoadProfiles() ([]domain.Profile, *string, error) {
	return s.profiles, s.activeID, s.profilesErr
}

// 資格情報取得
func (s *workspaceSQLRepositoryStub) GetCredential(string) (string, bool, error) {
	return s.credential, s.credentialOK, s.credentialErr
}

// 現在ワークスペース取得
func (s *workspaceSQLRepositoryStub) GetCurrentVerificationWorkspace(context.Context, string) (string, bool, error) {
	return s.currentID, s.currentActive, s.currentErr
}

// ワークスペース状態取得
func (s *workspaceSQLRepositoryStub) GetVerificationWorkspace(context.Context, string, string) (string, string, bool, error) {
	return s.state, s.name, s.stateExists, s.stateErr
}

// ワークスペースSQL実行
func (s *workspaceSQLRepositoryStub) ExecuteWorkspaceSQL(_ context.Context, _ domain.Profile, _ string, workspaceName, _ string, _ domain.WorkspaceSQLKind) (domain.WorkspaceSQLResult, error) {
	s.executedName = workspaceName

	return domain.WorkspaceSQLResult{}, s.executeErr
}

// ワークスペース実行計画取得
func (s *workspaceSQLRepositoryStub) ExplainWorkspaceSQL(_ context.Context, _ domain.Profile, _ string, workspaceName, _ string) (string, error) {
	s.executedName = workspaceName

	return s.explainPlan, s.explainErr
}

// 現在モード別ワークスペースSQL実行
func TestWorkspaceSQLUseCaseExecuteSQL(t *testing.T) {
	activeID := "profile-1"
	profile := domain.Profile{
		ID:       activeID,
		DBType:   domain.DBTypePostgres,
		Host:     "127.0.0.1",
		Database: "db_checker",
		Schema:   "app_schema",
	}
	tests := []struct {
		name          string
		currentActive bool
		state         string
		workspaceName string
		wantName      string
	}{
		{
			name:     "normal modeを通常schemaへ実行する",
			wantName: "",
		},
		{
			name:          "test modeを検証workspaceへ実行する",
			currentActive: true,
			state:         "test",
			workspaceName: "verification_case",
			wantName:      "verification_case",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := &workspaceSQLRepositoryStub{
				profiles:      []domain.Profile{profile},
				activeID:      &activeID,
				credential:    "secret",
				credentialOK:  true,
				currentID:     "scenario-1",
				currentActive: tt.currentActive,
				state:         tt.state,
				name:          tt.workspaceName,
				stateExists:   true,
			}
			useCase := NewWorkspaceSQLUseCase(repository)

			if _, err := useCase.ExecuteSQL(context.Background(), "SELECT * FROM users"); err != nil {
				t.Fatalf("ExecuteSQL() error = %v, want nil", err)
			}
			if got := repository.executedName; got != tt.wantName {
				t.Errorf("workspaceName = %q, want %q", got, tt.wantName)
			}
		})
	}
}

// 現在モード別ワークスペース実行計画取得
func TestWorkspaceSQLUseCaseExplainSQL(t *testing.T) {
	activeID := "profile-1"
	profile := domain.Profile{
		ID:       activeID,
		DBType:   domain.DBTypeMySQL,
		Host:     "127.0.0.1",
		Database: "workspace",
	}
	tests := []struct {
		name          string
		query         string
		currentActive bool
		workspaceName string
		wantName      string
		wantCode      apperr.Code
	}{
		{
			name:     "normal modeのSELECT計画を取得する",
			query:    "SELECT * FROM users",
			wantName: "",
		},
		{
			name:          "test modeのSELECT計画を取得する",
			query:         "SELECT * FROM users",
			currentActive: true,
			workspaceName: "verification_case",
			wantName:      "verification_case",
		},
		{
			name:     "更新SQLを拒否する",
			query:    "DELETE FROM users",
			wantCode: apperr.CodeSQLRejected,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := &workspaceSQLRepositoryStub{
				profiles:      []domain.Profile{profile},
				activeID:      &activeID,
				credentialOK:  true,
				currentActive: tt.currentActive,
				currentID:     "scenario-1",
				state:         "test",
				name:          tt.workspaceName,
				stateExists:   true,
				explainPlan:   `{"query_block":{"table":{"table_name":"users","access_type":"ALL"}}}`,
			}
			plan, err := NewWorkspaceSQLUseCase(repository).ExplainSQL(context.Background(), tt.query)
			if tt.wantCode != "" {
				appErr := apperr.As(err)
				if appErr == nil {
					t.Fatal("ExplainSQL() error = nil, want app error")
				}
				if got := appErr.Code; got != tt.wantCode {
					t.Errorf("Code = %q, want %q", got, tt.wantCode)
				}

				return
			}
			if err != nil {
				t.Fatalf("ExplainSQL() error = %v, want nil", err)
			}
			if got := repository.executedName; got != tt.wantName {
				t.Errorf("workspaceName = %q, want %q", got, tt.wantName)
			}
			if len(plan.Nodes) != 1 {
				t.Errorf("Nodes length = %d, want 1", len(plan.Nodes))
			}
		})
	}
}

// 実行計画取得エラー分類
func TestWorkspaceSQLUseCaseExplainSQLErrorClassification(t *testing.T) {
	activeID := "profile-1"
	profile := domain.Profile{
		ID:       activeID,
		DBType:   domain.DBTypeMySQL,
		Host:     "127.0.0.1",
		Database: "workspace",
	}
	postgresProfile := profile
	postgresProfile.DBType = domain.DBTypePostgres
	postgresProfile.Schema = "public"
	loadErr := errors.New("load failed")
	explainErr := errors.New("explain failed")
	tests := []struct {
		name       string
		repository *workspaceSQLRepositoryStub
		query      string
		wantCode   apperr.Code
		wantErr    error
	}{
		{
			name: "プロファイル読込失敗をそのまま返す",
			repository: &workspaceSQLRepositoryStub{
				profilesErr: loadErr,
			},
			query:   "SELECT 1",
			wantErr: loadErr,
		},
		{
			name: "アクティブプロファイル未選択を返す",
			repository: &workspaceSQLRepositoryStub{
				profiles: []domain.Profile{profile},
			},
			query:    "SELECT 1",
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name: "アクティブプロファイル未検出を返す",
			repository: &workspaceSQLRepositoryStub{
				activeID: &activeID,
			},
			query:    "SELECT 1",
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name: "リモートプロファイルを拒否する",
			repository: &workspaceSQLRepositoryStub{
				profiles: []domain.Profile{{
					ID:   activeID,
					Host: "192.0.2.1",
				}},
				activeID: &activeID,
			},
			query:    "SELECT 1",
			wantCode: apperr.CodeLocalDatabaseRequired,
		},
		{
			name: "資格情報未取得を計画取得失敗へ変換する",
			repository: &workspaceSQLRepositoryStub{
				profiles: []domain.Profile{profile},
				activeID: &activeID,
			},
			query:    "SELECT 1",
			wantCode: apperr.CodePlanLoadFailed,
		},
		{
			name: "ワークスペース読込失敗を計画取得失敗へ変換する",
			repository: &workspaceSQLRepositoryStub{
				profiles:     []domain.Profile{profile},
				activeID:     &activeID,
				credentialOK: true,
				currentErr:   errors.New("workspace failed"),
			},
			query:    "SELECT 1",
			wantCode: apperr.CodePlanLoadFailed,
		},
		{
			name: "不正な検証ワークスペースを計画取得失敗へ変換する",
			repository: &workspaceSQLRepositoryStub{
				profiles:      []domain.Profile{profile},
				activeID:      &activeID,
				credentialOK:  true,
				currentActive: true,
				currentID:     "scenario-1",
				state:         "normal",
				stateExists:   true,
			},
			query:    "SELECT 1",
			wantCode: apperr.CodePlanLoadFailed,
		},
		{
			name: "キャンセルをコンテキストエラーへ変換する",
			repository: &workspaceSQLRepositoryStub{
				profiles:     []domain.Profile{profile},
				activeID:     &activeID,
				credentialOK: true,
				explainErr:   context.Canceled,
			},
			query:    "SELECT 1",
			wantCode: apperr.CodeOperationCanceled,
		},
		{
			name: "実行計画取得失敗を安全なエラーへ変換する",
			repository: &workspaceSQLRepositoryStub{
				profiles:     []domain.Profile{profile},
				activeID:     &activeID,
				credentialOK: true,
				explainErr:   explainErr,
			},
			query:    "SELECT 1",
			wantCode: apperr.CodePlanLoadFailed,
		},
		{
			name: "不正な計画を計画取得失敗へ変換する",
			repository: &workspaceSQLRepositoryStub{
				profiles:     []domain.Profile{profile},
				activeID:     &activeID,
				credentialOK: true,
				explainPlan:  "invalid",
			},
			query:    "SELECT 1",
			wantCode: apperr.CodePlanLoadFailed,
		},
		{
			name: "PostgreSQLのschemaを名前空間に利用する",
			repository: &workspaceSQLRepositoryStub{
				profiles:     []domain.Profile{postgresProfile},
				activeID:     &activeID,
				credentialOK: true,
				explainPlan:  `[{"Plan":{"Node Type":"Result"}}]`,
			},
			query: "SELECT 1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewWorkspaceSQLUseCase(tt.repository).ExplainSQL(context.Background(), tt.query)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Errorf("ExplainSQL() error = %v, want %v", err, tt.wantErr)
				}

				return
			}
			appErr := apperr.As(err)
			if gotFound := appErr != nil; gotFound != (tt.wantCode != "") {
				t.Fatalf("app error found = %v, want %v", gotFound, tt.wantCode != "")
			}
			if tt.wantCode == "" {
				if err != nil {
					t.Errorf("ExplainSQL() error = %v, want nil", err)
				}

				return
			}
			if got := appErr.Code; got != tt.wantCode {
				t.Errorf("Code = %q, want %q", got, tt.wantCode)
			}
		})
	}
}

// 実行時エラー分類
func TestWorkspaceSQLUseCaseExecuteSQLErrorClassification(t *testing.T) {
	activeID := "profile-1"
	profile := domain.Profile{
		ID:       activeID,
		DBType:   domain.DBTypeMySQL,
		Host:     "127.0.0.1",
		Database: "workspace",
	}
	tests := []struct {
		name       string
		repository *workspaceSQLRepositoryStub
		wantCode   apperr.Code
	}{
		{
			name: "プロファイル読込失敗をそのまま返す",
			repository: &workspaceSQLRepositoryStub{
				profilesErr: errors.New("load failed"),
			},
			wantCode: "",
		},
		{
			name: "アクティブプロファイル未選択を返す",
			repository: &workspaceSQLRepositoryStub{
				profiles: []domain.Profile{profile},
			},
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name: "アクティブプロファイル未検出を返す",
			repository: &workspaceSQLRepositoryStub{
				activeID: &activeID,
			},
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name: "資格情報未取得を実行失敗へ変換する",
			repository: &workspaceSQLRepositoryStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID: &activeID,
			},
			wantCode: apperr.CodeSQLExecutionFailed,
		},
		{
			name: "ワークスペース取得失敗を実行失敗へ変換する",
			repository: &workspaceSQLRepositoryStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID:      &activeID,
				credentialOK:  true,
				currentActive: true,
				stateErr:      errors.New("workspace failed"),
			},
			wantCode: apperr.CodeSQLExecutionFailed,
		},
		{
			name: "拒否SQLを拒否コードへ変換する",
			repository: &workspaceSQLRepositoryStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID:     &activeID,
				credentialOK: true,
			},
			wantCode: apperr.CodeSQLRejected,
		},
		{
			name: "現在状態取得失敗を実行失敗へ変換する",
			repository: &workspaceSQLRepositoryStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID:     &activeID,
				credentialOK: true,
				currentErr:   errors.New("state failed"),
			},
			wantCode: apperr.CodeSQLExecutionFailed,
		},
		{
			name: "test以外の状態を実行失敗へ変換する",
			repository: &workspaceSQLRepositoryStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID:      &activeID,
				credentialOK:  true,
				currentActive: true,
				state:         "creating",
				stateExists:   true,
			},
			wantCode: apperr.CodeSQLExecutionFailed,
		},
		{
			name: "キャンセルをキャンセルコードへ変換する",
			repository: &workspaceSQLRepositoryStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID:     &activeID,
				credentialOK: true,
				executeErr:   context.Canceled,
			},
			wantCode: apperr.CodeOperationCanceled,
		},
		{
			name: "実行失敗を実行失敗コードへ変換する",
			repository: &workspaceSQLRepositoryStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID:     &activeID,
				credentialOK: true,
				executeErr:   errors.New("execute failed"),
			},
			wantCode: apperr.CodeSQLExecutionFailed,
		},
		{
			name: "期限超過をタイムアウトコードへ変換する",
			repository: &workspaceSQLRepositoryStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID:     &activeID,
				credentialOK: true,
				executeErr:   context.DeadlineExceeded,
			},
			wantCode: apperr.CodeOperationTimeout,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			query := "SELECT 1"
			if tt.wantCode == apperr.CodeSQLRejected {
				query = "CREATE TABLE users (id integer)"
			}
			_, err := NewWorkspaceSQLUseCase(tt.repository).ExecuteSQL(context.Background(), query)
			if tt.wantCode == "" {
				if err == nil || err.Error() != "load failed" {
					t.Errorf("ExecuteSQL() error = %v, want load failed", err)
				}

				return
			}
			if !apperr.IsCode(err, tt.wantCode) {
				t.Errorf("ExecuteSQL() error = %v, want %s", err, tt.wantCode)
			}
		})
	}
}

// リモート接続先拒否
func TestWorkspaceSQLUseCaseExecuteSQLRejectsRemoteHost(t *testing.T) {
	activeID := "profile-1"
	repository := &workspaceSQLRepositoryStub{
		profiles: []domain.Profile{{
			ID:       activeID,
			DBType:   domain.DBTypeMySQL,
			Host:     "192.0.2.1",
			Database: "db_checker",
		}},
		activeID: &activeID,
	}
	useCase := NewWorkspaceSQLUseCase(repository)

	_, err := useCase.ExecuteSQL(context.Background(), "SELECT 1")
	if !apperr.IsCode(err, apperr.CodeLocalDatabaseRequired) {
		t.Errorf("ExecuteSQL() error = %v, want %s", err, apperr.CodeLocalDatabaseRequired)
	}
}

// ホスト名接続先拒否
func TestWorkspaceSQLUseCaseExecuteSQLRejectsHostName(t *testing.T) {
	activeID := "profile-1"
	repository := &workspaceSQLRepositoryStub{
		profiles: []domain.Profile{{
			ID:       activeID,
			DBType:   domain.DBTypeMySQL,
			Host:     "localhost",
			Database: "db_checker",
		}},
		activeID: &activeID,
	}

	_, err := NewWorkspaceSQLUseCase(repository).ExecuteSQL(context.Background(), "SELECT 1")
	if !apperr.IsCode(err, apperr.CodeLocalDatabaseRequired) {
		t.Errorf("ExecuteSQL() error = %v, want %s", err, apperr.CodeLocalDatabaseRequired)
	}
}
