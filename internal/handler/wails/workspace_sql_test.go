package wails

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/yukihito-jokyu/DB-checker/internal/config"
	"github.com/yukihito-jokyu/DB-checker/internal/domain"
	apperr "github.com/yukihito-jokyu/DB-checker/internal/errors"
	applogger "github.com/yukihito-jokyu/DB-checker/internal/logger"
	"github.com/yukihito-jokyu/DB-checker/internal/usecase"
)

type workspaceSQLHandlerRepositoryStub struct {
	profile domain.Profile
	err     error
	result  domain.WorkspaceSQLResult
}

// 接続プロファイル取得
func (s workspaceSQLHandlerRepositoryStub) LoadProfiles() ([]domain.Profile, *string, error) {
	id := s.profile.ID

	return []domain.Profile{s.profile}, &id, nil
}

// 資格情報取得
func (workspaceSQLHandlerRepositoryStub) GetCredential(string) (string, bool, error) {
	return "secret", true, nil
}

// 現在ワークスペース取得
func (workspaceSQLHandlerRepositoryStub) GetCurrentVerificationWorkspace(context.Context, string) (string, bool, error) {
	return "", false, nil
}

// ワークスペース状態取得
func (workspaceSQLHandlerRepositoryStub) GetVerificationWorkspace(context.Context, string, string) (string, string, bool, error) {
	return "", "", false, nil
}

// ワークスペースSQL実行
func (s workspaceSQLHandlerRepositoryStub) ExecuteWorkspaceSQL(context.Context, domain.Profile, string, string, string, domain.WorkspaceSQLKind) (domain.WorkspaceSQLResult, error) {
	return s.result, s.err
}

// ワークスペースSQLハンドラー契約
func TestAppHandlerExecuteWorkspaceSQL(t *testing.T) {
	profile := domain.Profile{
		ID:       "profile",
		DBType:   domain.DBTypeMySQL,
		Host:     "127.0.0.1",
		Database: "workspace",
	}
	tests := []struct {
		name          string
		query         string
		repository    workspaceSQLHandlerRepositoryStub
		injectUseCase bool
		wantCode      string
		wantData      bool
	}{
		{
			name:  "成功時に安全なDTOを返す",
			query: "SELECT 1",
			repository: workspaceSQLHandlerRepositoryStub{
				profile: profile,
				result: domain.WorkspaceSQLResult{
					Columns: []string{"value"},
					Rows:    [][]any{{int64(1)}},
				},
			},
			injectUseCase: true,
			wantData:      true,
		},
		{
			name:  "拒否時にSQL_REJECTEDを返す",
			query: "DROP TABLE users",
			repository: workspaceSQLHandlerRepositoryStub{
				profile: profile,
			},
			injectUseCase: true,
			wantCode:      string(apperr.CodeSQLRejected),
		},
		{
			name:  "DB失敗時に詳細を返さない",
			query: "SELECT 1",
			repository: workspaceSQLHandlerRepositoryStub{
				profile: profile,
				err:     errors.New("password=secret"),
			},
			injectUseCase: true,
			wantCode:      string(apperr.CodeSQLExecutionFailed),
		},
		{
			name:     "依存未注入時に安全なエラーを返す",
			query:    "SELECT 1",
			wantCode: string(apperr.CodeSQLExecutionFailed),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			output := &bytes.Buffer{}
			logger := applogger.NewWithWriter(output, slog.LevelDebug)
			var handler *AppHandler
			if tt.injectUseCase {
				workspaceSQL := usecase.NewWorkspaceSQLUseCase(tt.repository)
				handler = NewAppHandlerWithUseCases(logger, config.NewStore(t.TempDir()), nil, nil, workspaceSQL)
			} else {
				handler = NewAppHandler(logger, config.NewStore(t.TempDir()), nil)
			}

			response := handler.ExecuteWorkspaceSQL(ExecuteWorkspaceSQLRequest{SQL: tt.query})
			if gotData := response.Data != nil; gotData != tt.wantData {
				t.Errorf("Data = %v, want %v", gotData, tt.wantData)
			}
			if tt.wantData {
				if got := response.Data.Columns; len(got) != 1 || got[0] != "value" {
					t.Errorf("Columns = %#v, want []string{\"value\"}", got)
				}

				return
			}
			if response.Error == nil {
				t.Fatal("Error = nil, want error response")
			}
			if got := response.Error.Code; got != tt.wantCode {
				t.Errorf("Error.Code = %q, want %q", got, tt.wantCode)
			}
			if got := output.String(); bytes.Contains([]byte(got), []byte("secret")) {
				t.Errorf("log = %q, want no credential", got)
			}
		})
	}
}
