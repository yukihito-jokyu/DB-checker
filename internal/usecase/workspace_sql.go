package usecase

import (
	"context"
	"errors"

	"github.com/yukihito-jokyu/DB-checker/internal/domain"
	apperr "github.com/yukihito-jokyu/DB-checker/internal/errors"
)

// ワークスペースSQL実行依存
type WorkspaceSQLRepository interface {
	LoadProfiles() ([]domain.Profile, *string, error)
	GetCredential(string) (string, bool, error)
	GetCurrentVerificationWorkspace(context.Context, string) (string, bool, error)
	GetVerificationWorkspace(context.Context, string, string) (state string, name string, exists bool, err error)
	ExecuteWorkspaceSQL(context.Context, domain.Profile, string, string, string, domain.WorkspaceSQLKind) (domain.WorkspaceSQLResult, error)
}

// ワークスペースSQLユースケース
type WorkspaceSQLUseCase struct{ repository WorkspaceSQLRepository }

// ワークスペースSQLユースケース生成
func NewWorkspaceSQLUseCase(repository WorkspaceSQLRepository) *WorkspaceSQLUseCase {
	return &WorkspaceSQLUseCase{repository: repository}
}

// 現在ワークスペースSQL実行
func (u *WorkspaceSQLUseCase) ExecuteSQL(ctx context.Context, query string) (domain.WorkspaceSQLResult, error) {
	profiles, activeID, err := u.repository.LoadProfiles()
	if err != nil {
		return domain.WorkspaceSQLResult{}, err
	}
	if activeID == nil {
		return domain.WorkspaceSQLResult{}, apperr.New(apperr.CodeProfileNotFound)
	}
	profile, found := findProfile(profiles, *activeID)
	if !found {
		return domain.WorkspaceSQLResult{}, apperr.New(apperr.CodeProfileNotFound)
	}
	if !domain.IsLocalDatabaseHost(profile.Host) {
		return domain.WorkspaceSQLResult{}, apperr.New(apperr.CodeLocalDatabaseRequired)
	}
	credential, found, err := u.repository.GetCredential(profile.ID)
	if err != nil || !found {
		return domain.WorkspaceSQLResult{}, apperr.New(apperr.CodeSQLExecutionFailed)
	}
	workspaceName := ""
	scenarioID, active, err := u.repository.GetCurrentVerificationWorkspace(ctx, profile.ID)
	if err != nil {
		return domain.WorkspaceSQLResult{}, apperr.New(apperr.CodeSQLExecutionFailed)
	}
	if active {
		state, name, exists, getErr := u.repository.GetVerificationWorkspace(ctx, profile.ID, scenarioID)
		if getErr != nil || !exists || state != "test" {
			return domain.WorkspaceSQLResult{}, apperr.New(apperr.CodeSQLExecutionFailed)
		}
		workspaceName = name
	}
	namespace := profile.Database
	if profile.DBType == domain.DBTypePostgres {
		namespace = profile.Schema
	}
	if workspaceName != "" {
		namespace = workspaceName
	}
	kind, err := domain.ValidateWorkspaceSQL(profile.DBType, query, namespace)
	if err != nil {
		return domain.WorkspaceSQLResult{}, apperr.Wrap(apperr.CodeSQLRejected, err)
	}
	result, err := u.repository.ExecuteWorkspaceSQL(ctx, profile, credential, workspaceName, query, kind)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return domain.WorkspaceSQLResult{}, apperr.FromContextError(err)
		}

		return domain.WorkspaceSQLResult{}, apperr.New(apperr.CodeSQLExecutionFailed)
	}

	return result, nil
}
