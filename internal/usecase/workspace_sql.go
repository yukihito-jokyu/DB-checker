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
	ExplainWorkspaceSQL(context.Context, domain.Profile, string, string, string) (string, error)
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

// 現在ワークスペース実行計画取得
func (u *WorkspaceSQLUseCase) ExplainSQL(ctx context.Context, query string) (domain.ExecutionPlan, error) {
	profiles, activeID, err := u.repository.LoadProfiles()
	if err != nil {
		return domain.ExecutionPlan{}, err
	}
	if activeID == nil {
		return domain.ExecutionPlan{}, apperr.New(apperr.CodeProfileNotFound)
	}
	profile, found := findProfile(profiles, *activeID)
	if !found {
		return domain.ExecutionPlan{}, apperr.New(apperr.CodeProfileNotFound)
	}
	if !domain.IsLocalDatabaseHost(profile.Host) {
		return domain.ExecutionPlan{}, apperr.New(apperr.CodeLocalDatabaseRequired)
	}
	credential, found, err := u.repository.GetCredential(profile.ID)
	if err != nil || !found {
		return domain.ExecutionPlan{}, apperr.New(apperr.CodePlanLoadFailed)
	}
	workspaceName := ""
	scenarioID, active, err := u.repository.GetCurrentVerificationWorkspace(ctx, profile.ID)
	if err != nil {
		return domain.ExecutionPlan{}, apperr.New(apperr.CodePlanLoadFailed)
	}
	if active {
		state, name, exists, getErr := u.repository.GetVerificationWorkspace(ctx, profile.ID, scenarioID)
		if getErr != nil || !exists || state != "test" {
			return domain.ExecutionPlan{}, apperr.New(apperr.CodePlanLoadFailed)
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
	if err := domain.ValidateWorkspaceExplainSQL(profile.DBType, query, namespace); err != nil {
		return domain.ExecutionPlan{}, apperr.Wrap(apperr.CodeSQLRejected, err)
	}
	rawPlan, err := u.repository.ExplainWorkspaceSQL(ctx, profile, credential, workspaceName, query)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return domain.ExecutionPlan{}, apperr.FromContextError(err)
		}

		return domain.ExecutionPlan{}, apperr.New(apperr.CodePlanLoadFailed)
	}
	plan, err := domain.NormalizeExecutionPlan(profile.DBType, rawPlan)
	if err != nil {
		return domain.ExecutionPlan{}, apperr.New(apperr.CodePlanLoadFailed)
	}

	return plan, nil
}
