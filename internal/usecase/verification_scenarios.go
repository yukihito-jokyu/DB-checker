package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/yukihito-jokyu/DB-checker/internal/domain"
	apperr "github.com/yukihito-jokyu/DB-checker/internal/errors"
)

// シナリオ用プロファイルリポジトリ
type VerificationScenarioProfileRepository interface {
	LoadProfiles() ([]domain.Profile, *string, error)
}

// 検証実行プレビュー用リポジトリ
type VerificationRunPreviewRepository interface {
	GetCredential(string) (credential string, found bool, err error)
	InspectSchema(context.Context, domain.Profile, string) (domain.Schema, error)
}

// シナリオリポジトリ
type VerificationScenarioRepository interface {
	CreateVerificationScenario(context.Context, string, domain.VerificationScenario) error
	ListVerificationScenarios(context.Context, string) ([]domain.VerificationScenarioSummary, error)
	ListVerificationRuns(context.Context, string, string) ([]domain.VerificationRunSummary, error)
	GetVerificationScenario(context.Context, string, string) (domain.VerificationScenario, bool, error)
	UpdateVerificationScenario(context.Context, string, domain.VerificationScenario) (bool, error)
	DeleteVerificationScenario(context.Context, string, string, bool) (bool, bool, bool, error)
}

// 検証ワークスペース状態リポジトリ
type VerificationWorkspaceStateRepository interface {
	GetVerificationWorkspace(context.Context, string, string) (string, string, bool, error)
	SaveVerificationWorkspace(context.Context, string, string, string, string) error
	DeleteVerificationWorkspace(context.Context, string, string) error
	GetCurrentVerificationWorkspace(context.Context, string) (string, bool, error)
	SaveCurrentVerificationWorkspace(context.Context, string, string) error
	DeleteCurrentVerificationWorkspace(context.Context, string, string) error
	CreateVerificationRun(context.Context, string, string, string) error
	GetVerificationRunState(context.Context, string, string) (string, string, bool, error)
	GetActiveVerificationRun(context.Context, string, string) (string, string, bool, error)
	UpdateVerificationRunState(context.Context, string, string, string) (bool, error)
	CancelVerificationRun(context.Context, string, string) (bool, error)
	IsVerificationScenarioBusy(context.Context, string, string) (bool, error)
	IsVerificationRunBusy(context.Context, string, string) (bool, error)
}

// 検証実行結果リポジトリ
type VerificationRunResultRepository interface {
	GetVerificationRun(context.Context, string, string) (domain.VerificationRun, bool, error)
	SaveVerificationRunResult(context.Context, string, domain.VerificationRun) (bool, error)
	FinishVerificationRun(context.Context, string, domain.VerificationRun) (string, bool, error)
}

// 検証実行先リポジトリ
type VerificationRunExecutionRepository interface {
	GetCredential(string) (string, bool, error)
	InspectSchema(context.Context, domain.Profile, string) (domain.Schema, error)
	ExecuteWorkspaceSQL(context.Context, domain.Profile, string, string, string, domain.WorkspaceSQLKind) (domain.WorkspaceSQLResult, error)
	ExplainWorkspaceSQL(context.Context, domain.Profile, string, string, string) (string, error)
}

// 現在の検証ワークスペース取得
func (u *VerificationScenarioUseCase) GetVerificationWorkspace(ctx context.Context) (domain.VerificationWorkspace, error) {
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return domain.VerificationWorkspace{}, err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return domain.VerificationWorkspace{}, apperr.New(apperr.CodeProfileNotFound)
	}
	states, ok := u.repository.(VerificationWorkspaceStateRepository)
	if !ok {
		return domain.VerificationWorkspace{}, apperr.New(apperr.CodeScenarioStoreFailed)
	}

	scenarioID, found, err := states.GetCurrentVerificationWorkspace(ctx, *activeID)
	if err != nil {
		return domain.VerificationWorkspace{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !found {
		return domain.VerificationWorkspace{Mode: "normal"}, nil
	}
	state, name, found, err := states.GetVerificationWorkspace(ctx, *activeID, scenarioID)
	if err != nil {
		return domain.VerificationWorkspace{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !found || state != "test" || name != verificationWorkspaceName(*activeID, scenarioID) {
		return domain.VerificationWorkspace{Mode: "normal"}, nil
	}
	runID, runState, runFound, err := states.GetActiveVerificationRun(ctx, *activeID, scenarioID)
	if err != nil {
		return domain.VerificationWorkspace{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	workspace := domain.VerificationWorkspace{
		Mode:          "test",
		ScenarioID:    &scenarioID,
		WorkspaceName: &name,
	}
	if runFound {
		workspace.RunID = &runID
		workspace.RunState = &runState
	}

	return workspace, nil
}

// 検証先リポジトリ
type VerificationWorkspaceRepository interface {
	CreateWorkspace(context.Context, domain.Profile, string) error
	DeleteWorkspace(context.Context, domain.Profile, string) error
}

// アクティブプロファイルのシナリオ削除
func (u *VerificationScenarioUseCase) DeleteVerificationScenario(ctx context.Context, scenarioID string, removeWorkspace bool) (bool, error) {
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return false, err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return false, apperr.New(apperr.CodeProfileNotFound)
	}

	workspaceRemoved := false
	stateRepository, stateSupported := u.repository.(VerificationWorkspaceStateRepository)
	if stateSupported {
		workspaceState, workspaceName, workspaceFound, stateErr := stateRepository.GetVerificationWorkspace(ctx, *activeID, scenarioID)
		if stateErr != nil {
			return false, apperr.Wrap(apperr.CodeScenarioStoreFailed, stateErr)
		}
		if workspaceFound && workspaceName != verificationWorkspaceName(*activeID, scenarioID) {
			return false, apperr.New(apperr.CodeVerificationNamespaceFailed)
		}
		runBusy, runStateErr := stateRepository.IsVerificationRunBusy(ctx, *activeID, scenarioID)
		if runStateErr != nil {
			return false, apperr.Wrap(apperr.CodeScenarioStoreFailed, runStateErr)
		}
		if runBusy {
			return false, apperr.New(apperr.CodeScenarioBusy)
		}
		if workspaceFound && !removeWorkspace {
			return false, apperr.New(apperr.CodeScenarioBusy)
		}
		if workspaceFound && (workspaceState == "active" || workspaceState == "test") {
			return false, apperr.New(apperr.CodeScenarioBusy)
		}
		if workspaceFound && removeWorkspace {
			if u.workspace == nil {
				return false, apperr.New(apperr.CodeVerificationNamespaceFailed)
			}
			if err := stateRepository.SaveVerificationWorkspace(ctx, *activeID, scenarioID, workspaceName, "deleting"); err != nil {
				return false, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
			}
			if err := u.workspace.DeleteWorkspace(ctx, activeProfile(profiles, *activeID), workspaceName); err != nil {
				return false, apperr.Wrap(apperr.CodeVerificationNamespaceFailed, err)
			}
			if err := stateRepository.DeleteVerificationWorkspace(ctx, *activeID, scenarioID); err != nil {
				return false, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
			}
			workspaceRemoved = true
		}
	}

	found, repositoryWorkspaceRemoved, busy, err := u.repository.DeleteVerificationScenario(ctx, *activeID, scenarioID, false)
	if err != nil {
		return false, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if busy {
		return false, apperr.New(apperr.CodeScenarioBusy)
	}
	if !found {
		return false, apperr.New(apperr.CodeScenarioNotFound)
	}

	return workspaceRemoved || repositoryWorkspaceRemoved, nil
}

// 検証ワークスペース終了
func (u *VerificationScenarioUseCase) ExitVerificationWorkspace(ctx context.Context) (domain.VerificationWorkspace, error) {
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return domain.VerificationWorkspace{}, err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return domain.VerificationWorkspace{}, apperr.New(apperr.CodeProfileNotFound)
	}
	states, ok := u.repository.(VerificationWorkspaceStateRepository)
	if !ok {
		return domain.VerificationWorkspace{}, apperr.New(apperr.CodeScenarioStoreFailed)
	}

	scenarioID, found, err := states.GetCurrentVerificationWorkspace(ctx, *activeID)
	if err != nil {
		return domain.VerificationWorkspace{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !found {
		return domain.VerificationWorkspace{Mode: "normal"}, nil
	}
	state, name, exists, err := states.GetVerificationWorkspace(ctx, *activeID, scenarioID)
	if err != nil {
		return domain.VerificationWorkspace{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !exists || state == "inactive" {
		if err := states.DeleteCurrentVerificationWorkspace(ctx, *activeID, scenarioID); err != nil {
			return domain.VerificationWorkspace{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
		}

		return domain.VerificationWorkspace{Mode: "normal"}, nil
	}
	if state != "test" {
		return domain.VerificationWorkspace{Mode: "normal"}, nil
	}
	busy, err := states.IsVerificationRunBusy(ctx, *activeID, scenarioID)
	if err != nil {
		return domain.VerificationWorkspace{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if busy {
		return domain.VerificationWorkspace{}, apperr.New(apperr.CodeScenarioBusy)
	}
	if err := states.SaveVerificationWorkspace(ctx, *activeID, scenarioID, name, "inactive"); err != nil {
		return domain.VerificationWorkspace{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if err := states.DeleteCurrentVerificationWorkspace(ctx, *activeID, scenarioID); err != nil {
		return domain.VerificationWorkspace{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}

	return domain.VerificationWorkspace{Mode: "normal"}, nil
}

// 検証ワークスペース開始
func (u *VerificationScenarioUseCase) EnterVerificationWorkspace(ctx context.Context, scenarioID string) (string, error) {
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return "", err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return "", apperr.New(apperr.CodeProfileNotFound)
	}
	if u.workspace == nil {
		return "", apperr.New(apperr.CodeVerificationNamespaceFailed)
	}
	states, ok := u.repository.(VerificationWorkspaceStateRepository)
	if !ok {
		return "", apperr.New(apperr.CodeScenarioStoreFailed)
	}
	_, found, err := u.repository.GetVerificationScenario(ctx, *activeID, scenarioID)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !found {
		return "", apperr.New(apperr.CodeScenarioNotFound)
	}
	currentScenarioID, currentFound, err := states.GetCurrentVerificationWorkspace(ctx, *activeID)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if currentFound && currentScenarioID != scenarioID {
		busy, err := states.IsVerificationRunBusy(ctx, *activeID, currentScenarioID)
		if err != nil {
			return "", apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
		}
		if busy {
			return "", apperr.New(apperr.CodeScenarioBusy)
		}
		currentState, currentName, currentExists, err := states.GetVerificationWorkspace(ctx, *activeID, currentScenarioID)
		if err != nil {
			return "", apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
		}
		if currentExists && currentState == "test" {
			if err := states.SaveVerificationWorkspace(ctx, *activeID, currentScenarioID, currentName, "inactive"); err != nil {
				return "", apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
			}
		}
		if err := states.DeleteCurrentVerificationWorkspace(ctx, *activeID, currentScenarioID); err != nil {
			return "", apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
		}
	}
	state, name, exists, err := states.GetVerificationWorkspace(ctx, *activeID, scenarioID)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if exists && name != verificationWorkspaceName(*activeID, scenarioID) {
		return "", apperr.New(apperr.CodeVerificationNamespaceFailed)
	}
	if currentFound && currentScenarioID == scenarioID && exists && state == "test" {
		return name, nil
	}
	if exists && (state == "active" || state == "test" || state == "deleting") {
		return "", apperr.New(apperr.CodeScenarioBusy)
	}
	createWorkspace := false
	if !exists {
		name = verificationWorkspaceName(*activeID, scenarioID)
		if err := states.SaveVerificationWorkspace(ctx, *activeID, scenarioID, name, "creating"); err != nil {
			return "", apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
		}
		createWorkspace = true
	} else if state == "inactive" {
		// 既存workspaceは通常namespaceの後続変更を反映せず、そのまま再利用する。
	} else if state == "creating" {
		createWorkspace = true
	}
	if createWorkspace {
		if err := u.workspace.CreateWorkspace(ctx, activeProfile(profiles, *activeID), name); err != nil {
			return "", apperr.Wrap(apperr.CodeVerificationNamespaceFailed, err)
		}
	}
	if err := states.SaveVerificationWorkspace(ctx, *activeID, scenarioID, name, "test"); err != nil {
		return "", apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if err := states.SaveCurrentVerificationWorkspace(ctx, *activeID, scenarioID); err != nil {
		return "", apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}

	return name, nil
}

// 検証実行開始受付
func (u *VerificationScenarioUseCase) StartVerificationRun(ctx context.Context, scenarioID string) (string, error) {
	runID := uuid.NewString()
	if err := u.prepareVerificationRun(ctx, scenarioID, runID, true); err != nil {
		return "", err
	}

	return runID, nil
}

// 検証シナリオ実行
func (u *VerificationScenarioUseCase) RunVerificationScenario(ctx context.Context, scenarioID, runID string, progress func(domain.VerificationRunPhaseCount)) (domain.VerificationRun, error) {
	run := newVerificationRun(scenarioID, runID)
	if u.execution == nil {
		return u.finishVerificationRun(context.Background(), run, "failed", progress, 0, 0, apperr.New(apperr.CodeScenarioStoreFailed))
	}
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return u.finishVerificationRun(context.Background(), run, "failed", progress, 0, 0, err)
	}
	if activeID == nil {
		return u.finishVerificationRun(context.Background(), run, "failed", progress, 0, 0, apperr.New(apperr.CodeProfileNotFound))
	}
	profile, found := findProfile(profiles, *activeID)
	if !found {
		return u.finishVerificationRun(context.Background(), run, "failed", progress, 0, 0, apperr.New(apperr.CodeProfileNotFound))
	}
	states, ok := u.repository.(VerificationWorkspaceStateRepository)
	if !ok {
		return u.finishVerificationRun(context.Background(), run, "failed", progress, 0, 0, apperr.New(apperr.CodeScenarioStoreFailed))
	}
	state, workspace, found, err := states.GetVerificationWorkspace(ctx, profile.ID, scenarioID)
	if err != nil || !found || state != "test" {
		return u.finishVerificationRun(context.Background(), run, "failed", progress, 0, 0, apperr.New(apperr.CodeScenarioBusy))
	}
	scenario, found, err := u.repository.GetVerificationScenario(ctx, profile.ID, scenarioID)
	if err != nil || !found {
		return u.finishVerificationRun(context.Background(), run, "failed", progress, 0, 0, apperr.New(apperr.CodeScenarioNotFound))
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(domain.VerificationScenarioTimeLimitSeconds(scenario))*time.Second)
	defer cancel()
	credential, found, err := u.execution.GetCredential(profile.ID)
	if err != nil || !found {
		return u.finishVerificationRun(context.Background(), run, "failed", progress, 0, 0, apperr.New(apperr.CodeCredentialUnavailable))
	}
	schema, err := u.execution.InspectSchema(ctx, profile, credential)
	if err != nil {
		if ctx.Err() != nil {
			return u.finishVerificationRun(ctx, run, "canceled", progress, 0, 0, ctx.Err())
		}

		return u.finishVerificationRun(context.Background(), run, "failed", progress, 0, 0, apperr.New(apperr.CodeSchemaLoadFailed))
	}
	plan, err := domain.NewVerificationRunPlan(scenario, schema)
	if err != nil {
		return u.finishVerificationRun(context.Background(), run, "failed", progress, 0, 0, apperr.Wrap(apperr.CodeValidationFailed, err))
	}
	if err := ctx.Err(); err != nil {
		return u.finishVerificationRun(ctx, run, "canceled", progress, 0, 0, err)
	}
	if err := u.UpdateVerificationRunState(ctx, runID, "running"); err != nil {
		return u.finishVerificationRun(context.Background(), run, "failed", progress, 0, 0, err)
	}
	run.State = "running"
	total := len(plan.DeleteOrder) + len(plan.SQL)*(plan.WarmupRuns+plan.Iterations+1)
	for _, table := range plan.InsertOrder {
		total += table.RowCount
	}
	completed := 0
	for _, table := range plan.DeleteOrder {
		if err := ctx.Err(); err != nil {
			return u.finishVerificationRun(ctx, run, "canceled", progress, completed, total, err)
		}
		_, err := u.execution.ExecuteWorkspaceSQL(ctx, profile, credential, workspace, "DELETE FROM "+verificationRunIdentifier(profile.DBType, table.Name), domain.WorkspaceSQLDelete)
		if err != nil {
			return u.finishVerificationRun(ctx, run, "failed", progress, completed, total, err)
		}
		completed++
		count := domain.VerificationRunPhaseCount{Phase: "delete", Completed: completed, Total: total, Succeeded: completed}
		run.PhaseCounts = append(run.PhaseCounts, count)
		progress(count)
	}
	for _, table := range plan.InsertOrder {
		for row := 1; row <= table.RowCount; row++ {
			if err := ctx.Err(); err != nil {
				return u.finishVerificationRun(ctx, run, "canceled", progress, completed, total, err)
			}
			statement, err := verificationRunInsertStatement(profile.DBType, table, row, plan.InsertOrder, schema.ForeignKeys)
			if err != nil {
				return u.finishVerificationRun(ctx, run, "failed", progress, completed, total, err)
			}
			if _, err := u.execution.ExecuteWorkspaceSQL(ctx, profile, credential, workspace, statement, domain.WorkspaceSQLInsert); err != nil {
				return u.finishVerificationRun(ctx, run, "failed", progress, completed, total, err)
			}
			completed++
			count := domain.VerificationRunPhaseCount{Phase: "insert", Completed: completed, Total: total, Succeeded: completed}
			run.PhaseCounts = append(run.PhaseCounts, count)
			progress(count)
		}
	}
	for _, query := range plan.SQL {
		for index := 0; index < plan.WarmupRuns; index++ {
			if _, err := u.execution.ExecuteWorkspaceSQL(ctx, profile, credential, workspace, query, domain.WorkspaceSQLSelect); err != nil {
				return u.finishVerificationRun(ctx, run, "failed", progress, completed, total, err)
			}
			completed++
			count := domain.VerificationRunPhaseCount{Phase: "warmup", Completed: completed, Total: total, Succeeded: completed}
			run.PhaseCounts = append(run.PhaseCounts, count)
			progress(count)
		}
		for index := 0; index < plan.Iterations; index++ {
			result, err := u.execution.ExecuteWorkspaceSQL(ctx, profile, credential, workspace, query, domain.WorkspaceSQLSelect)
			if err != nil {
				return u.finishVerificationRun(ctx, run, "failed", progress, completed, total, err)
			}
			run.Measurements = append(run.Measurements, domain.VerificationRunMeasurement{Name: query, ElapsedMilliseconds: result.ElapsedMS, RowCount: len(result.Rows)})
			completed++
			count := domain.VerificationRunPhaseCount{Phase: "measure", Completed: completed, Total: total, Succeeded: completed}
			run.PhaseCounts = append(run.PhaseCounts, count)
			progress(count)
		}
		rawPlan, err := u.execution.ExplainWorkspaceSQL(ctx, profile, credential, workspace, query)
		if err != nil {
			return u.finishVerificationRun(ctx, run, "failed", progress, completed, total, err)
		}
		plan, err := domain.NormalizeExecutionPlan(profile.DBType, rawPlan)
		if err != nil {
			return u.finishVerificationRun(ctx, run, "failed", progress, completed, total, err)
		}
		run.PlanSummaries = append(run.PlanSummaries, verificationRunPlanSummaries(query, plan.Nodes)...)
		completed++
		count := domain.VerificationRunPhaseCount{Phase: "plan", Completed: completed, Total: total, Succeeded: completed}
		run.PhaseCounts = append(run.PhaseCounts, count)
		progress(count)
	}

	return u.finishVerificationRun(ctx, run, "succeeded", progress, completed, total, nil)
}

// 検証実行終端処理
func (u *VerificationScenarioUseCase) finishVerificationRun(_ context.Context, run domain.VerificationRun, state string, progress func(domain.VerificationRunPhaseCount), completed, total int, cause error) (domain.VerificationRun, error) {
	if errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) {
		state = "canceled"
	}
	if cause != nil {
		run.Observations = append(run.Observations, domain.VerificationRunObservation{Kind: state, Message: "verification run " + state})
	}
	if state == "failed" {
		count := domain.VerificationRunPhaseCount{Phase: "failed", Completed: completed + 1, Total: total, Succeeded: completed, Failed: 1}
		run.PhaseCounts = append(run.PhaseCounts, count)
		progress(count)
	}
	run.State = state
	state, err := u.finishVerificationRunAtomically(context.Background(), run, state)
	if err != nil {
		return domain.VerificationRun{}, err
	}
	run.State = state
	if cause != nil && state == "failed" {
		return run, apperr.New(apperr.CodeVerificationRunFailed)
	}

	return run, nil
}

// 検証実行初期値
func newVerificationRun(scenarioID, runID string) domain.VerificationRun {
	return domain.VerificationRun{RunID: runID, ScenarioID: scenarioID, State: "prepared", PhaseCounts: []domain.VerificationRunPhaseCount{}, Measurements: []domain.VerificationRunMeasurement{}, Observations: []domain.VerificationRunObservation{}, PlanSummaries: []domain.VerificationRunPlanSummary{}}
}

// 検証実行終端化
func (u *VerificationScenarioUseCase) finishVerificationRunAtomically(ctx context.Context, run domain.VerificationRun, requestedState string) (string, error) {
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return "", err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return "", apperr.New(apperr.CodeProfileNotFound)
	}
	if run.RunID == "" || run.ScenarioID == "" {
		return "", apperr.New(apperr.CodeValidationFailed)
	}
	results, ok := u.repository.(VerificationRunResultRepository)
	if !ok {
		return "", apperr.New(apperr.CodeScenarioStoreFailed)
	}

	state, saved, err := results.FinishVerificationRun(ctx, *activeID, run)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !saved {
		return "", apperr.New(apperr.CodeScenarioNotFound)
	}
	if state != requestedState && state != "canceled" {
		return "", apperr.New(apperr.CodeScenarioStoreFailed)
	}

	return state, nil
}

// 検証実行計画要約変換
func verificationRunPlanSummaries(operation string, nodes []domain.ExecutionPlanNode) []domain.VerificationRunPlanSummary {
	summaries := make([]domain.VerificationRunPlanSummary, 0, len(nodes))
	for _, node := range nodes {
		summary := domain.VerificationRunPlanSummary{Operation: operation, NodeType: node.NodeType, UsesIndex: node.IndexName != nil}
		if node.EstimatedRows != nil {
			value := int(*node.EstimatedRows)
			summary.EstimatedRows = &value
		}
		if node.ActualRows != nil {
			value := int(*node.ActualRows)
			summary.ActualRows = &value
		}
		summaries = append(summaries, summary)
		summaries = append(summaries, verificationRunPlanSummaries(operation, node.Children)...)
	}

	return summaries
}

// 検証実行識別子引用
func verificationRunIdentifier(dbType domain.DBType, name string) string {
	if dbType == domain.DBTypeMySQL {
		return "`" + strings.ReplaceAll(name, "`", "``") + "`"
	}

	return fmt.Sprintf(`"%s"`, strings.ReplaceAll(name, `"`, `""`))
}

// 検証投入SQL生成
func verificationRunInsertStatement(dbType domain.DBType, table domain.VerificationRunPlanTable, row int, tables []domain.VerificationRunPlanTable, foreignKeys []domain.ForeignKey) (string, error) {
	columns := make([]string, 0, len(table.Columns))
	values := make([]string, 0, len(table.Columns))
	for _, column := range table.Columns {
		foreignKey, isForeignKey := verificationRunForeignKey(table.Name, column.Name, foreignKeys)
		if column.IsGenerated || (column.DefaultValue != nil && !isForeignKey) {
			continue
		}
		columns = append(columns, verificationRunIdentifier(dbType, column.Name))
		value := row
		if isForeignKey {
			parentRows := verificationRunTableRows(tables, foreignKey.ToTable)
			if parentRows == 0 || !verificationRunCanGenerateForeignKey(tables, foreignKey) {
				return "", domain.ErrInvalidVerificationScenarioDraft
			}
			value = ((row - 1) % parentRows) + 1
		}
		values = append(values, verificationRunColumnValue(column.DataType, value))
	}
	if len(columns) == 0 {
		if dbType == domain.DBTypeMySQL {
			return "INSERT INTO " + verificationRunIdentifier(dbType, table.Name) + " () VALUES ()", nil
		}

		return "INSERT INTO " + verificationRunIdentifier(dbType, table.Name) + " DEFAULT VALUES", nil
	}

	return "INSERT INTO " + verificationRunIdentifier(dbType, table.Name) + " (" + strings.Join(columns, ", ") + ") VALUES (" + strings.Join(values, ", ") + ")", nil
}

// 外部キー定義取得
func verificationRunForeignKey(tableName, columnName string, foreignKeys []domain.ForeignKey) (domain.ForeignKey, bool) {
	for _, foreignKey := range foreignKeys {
		if foreignKey.FromTable != tableName {
			continue
		}
		for _, from := range foreignKey.FromColumns {
			if from == columnName {
				return foreignKey, true
			}
		}
	}

	return domain.ForeignKey{}, false
}

// 外部キー決定値生成可否
func verificationRunCanGenerateForeignKey(tables []domain.VerificationRunPlanTable, foreignKey domain.ForeignKey) bool {
	if len(foreignKey.FromColumns) != 1 || len(foreignKey.ToColumns) != 1 {
		return false
	}
	for _, table := range tables {
		if table.Name != foreignKey.ToTable {
			continue
		}
		for _, column := range table.Columns {
			if column.Name == foreignKey.ToColumns[0] {
				return !column.IsGenerated && column.DefaultValue == nil
			}
		}
	}

	return false
}

// 検証対象行数取得
func verificationRunTableRows(tables []domain.VerificationRunPlanTable, name string) int {
	for _, table := range tables {
		if table.Name == name {
			return table.RowCount
		}
	}

	return 0
}

// 検証列決定値生成
func verificationRunColumnValue(dataType string, value int) string {
	typeName := strings.ToLower(dataType)
	if strings.Contains(typeName, "bool") {
		if value%2 == 0 {
			return "FALSE"
		}

		return "TRUE"
	}
	if strings.Contains(typeName, "uuid") {
		return fmt.Sprintf("'00000000-0000-0000-0000-%012d'", value)
	}
	if strings.Contains(typeName, "json") {
		return fmt.Sprintf("'{\"value\":%d}'", value)
	}
	if strings.Contains(typeName, "date") && !strings.Contains(typeName, "time") {
		return fmt.Sprintf("'2020-01-%02d'", ((value-1)%28)+1)
	}
	if strings.Contains(typeName, "time") {
		return fmt.Sprintf("'2020-01-01 00:00:%02d'", value%60)
	}
	if strings.Contains(typeName, "char") || strings.Contains(typeName, "text") {
		return "'v" + fmt.Sprintf("%d", value) + "'"
	}

	return fmt.Sprintf("%d", value)
}

// 検証実行状態作成
func (u *VerificationScenarioUseCase) PrepareVerificationRun(ctx context.Context, scenarioID, runID string) error {
	return u.prepareVerificationRun(ctx, scenarioID, runID, false)
}

// 検証実行状態作成処理
func (u *VerificationScenarioUseCase) prepareVerificationRun(ctx context.Context, scenarioID, runID string, requireCurrentWorkspace bool) error {
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return apperr.New(apperr.CodeProfileNotFound)
	}
	states, ok := u.repository.(VerificationWorkspaceStateRepository)
	if !ok {
		return apperr.New(apperr.CodeScenarioStoreFailed)
	}
	if scenarioID == "" || runID == "" {
		return apperr.New(apperr.CodeValidationFailed)
	}
	_, found, err := u.repository.GetVerificationScenario(ctx, *activeID, scenarioID)
	if err != nil {
		return apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !found {
		return apperr.New(apperr.CodeScenarioNotFound)
	}
	if requireCurrentWorkspace {
		currentScenarioID, currentFound, err := states.GetCurrentVerificationWorkspace(ctx, *activeID)
		if err != nil {
			return apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
		}
		if !currentFound || currentScenarioID != scenarioID {
			return apperr.New(apperr.CodeScenarioBusy)
		}
	}
	workspaceState, workspaceName, workspaceFound, err := states.GetVerificationWorkspace(ctx, *activeID, scenarioID)
	if err != nil {
		return apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !workspaceFound || workspaceState != "test" {
		return apperr.New(apperr.CodeScenarioBusy)
	}
	if requireCurrentWorkspace && workspaceName != verificationWorkspaceName(*activeID, scenarioID) {
		return apperr.New(apperr.CodeVerificationNamespaceFailed)
	}
	_, _, runFound, err := states.GetVerificationRunState(ctx, *activeID, runID)
	if err != nil {
		return apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if runFound {
		return apperr.New(apperr.CodeValidationFailed)
	}
	busy, err := states.IsVerificationRunBusy(ctx, *activeID, scenarioID)
	if err != nil {
		return apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if busy {
		return apperr.New(apperr.CodeScenarioBusy)
	}
	if err := states.CreateVerificationRun(ctx, *activeID, scenarioID, runID); err != nil {
		if errors.Is(err, apperr.ErrVerificationRunAlreadyActive) {
			return apperr.New(apperr.CodeScenarioBusy)
		}

		return apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}

	return nil
}

// 検証実行状態更新
func (u *VerificationScenarioUseCase) UpdateVerificationRunState(ctx context.Context, runID, state string) error {
	if state != "prepared" && state != "running" && state != "canceling" && state != "succeeded" && state != "failed" && state != "canceled" {
		return apperr.New(apperr.CodeValidationFailed)
	}
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return apperr.New(apperr.CodeProfileNotFound)
	}
	states, ok := u.repository.(VerificationWorkspaceStateRepository)
	if !ok {
		return apperr.New(apperr.CodeScenarioStoreFailed)
	}
	_, currentState, found, err := states.GetVerificationRunState(ctx, *activeID, runID)
	if err != nil {
		return apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !found {
		return apperr.New(apperr.CodeScenarioNotFound)
	}
	if !isAllowedVerificationRunTransition(currentState, state) {
		return apperr.New(apperr.CodeValidationFailed)
	}
	updated, err := states.UpdateVerificationRunState(ctx, *activeID, runID, state)
	if err != nil {
		return apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !updated {
		return apperr.New(apperr.CodeScenarioNotFound)
	}

	return nil
}

// 検証実行中断受付
func (u *VerificationScenarioUseCase) CancelVerificationRun(ctx context.Context, runID string) error {
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return apperr.New(apperr.CodeProfileNotFound)
	}
	states, ok := u.repository.(VerificationWorkspaceStateRepository)
	if !ok {
		return apperr.New(apperr.CodeScenarioStoreFailed)
	}
	_, currentState, found, err := states.GetVerificationRunState(ctx, *activeID, runID)
	if err != nil {
		return apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !found {
		return apperr.New(apperr.CodeScenarioNotFound)
	}
	if currentState != "prepared" && currentState != "running" {
		return apperr.New(apperr.CodeValidationFailed)
	}
	updated, err := states.CancelVerificationRun(ctx, *activeID, runID)
	if err != nil {
		return apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !updated {
		return apperr.New(apperr.CodeValidationFailed)
	}

	return nil
}

// 検証実行状態遷移判定
func isAllowedVerificationRunTransition(current, next string) bool {
	return (current == "prepared" && (next == "running" || next == "canceling" || next == "failed" || next == "canceled")) ||
		(current == "running" && (next == "canceling" || next == "succeeded" || next == "failed")) ||
		(current == "canceling" && (next == "canceled" || next == "failed"))
}

// アクティブプロファイルへのシナリオ作成
func (u *VerificationScenarioUseCase) CreateVerificationScenario(ctx context.Context, draft domain.VerificationScenarioDraft) (domain.VerificationScenario, error) {
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return domain.VerificationScenario{}, err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return domain.VerificationScenario{}, apperr.New(apperr.CodeProfileNotFound)
	}

	scenario, err := draft.NewVerificationScenario(uuid.NewString(), time.Now().UTC())
	if err != nil {
		if errors.Is(err, domain.ErrPrimaryKeyRequired) {
			return domain.VerificationScenario{}, apperr.Wrap(apperr.CodePrimaryKeyRequired, err)
		}

		return domain.VerificationScenario{}, apperr.Wrap(apperr.CodeValidationFailed, err)
	}
	if err := u.repository.CreateVerificationScenario(ctx, *activeID, scenario); err != nil {
		return domain.VerificationScenario{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}

	return scenario, nil
}

// アクティブプロファイルのシナリオ詳細取得
func (u *VerificationScenarioUseCase) GetVerificationScenario(ctx context.Context, scenarioID string) (domain.VerificationScenario, error) {
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return domain.VerificationScenario{}, err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return domain.VerificationScenario{}, apperr.New(apperr.CodeProfileNotFound)
	}

	scenario, found, err := u.repository.GetVerificationScenario(ctx, *activeID, scenarioID)
	if err != nil {
		return domain.VerificationScenario{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !found {
		return domain.VerificationScenario{}, apperr.New(apperr.CodeScenarioNotFound)
	}

	return scenario, nil
}

// アクティブプロファイルのシナリオ複製
func (u *VerificationScenarioUseCase) DuplicateVerificationScenario(ctx context.Context, scenarioID string) (domain.VerificationScenario, error) {
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return domain.VerificationScenario{}, err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return domain.VerificationScenario{}, apperr.New(apperr.CodeProfileNotFound)
	}

	existing, found, err := u.repository.GetVerificationScenario(ctx, *activeID, scenarioID)
	if err != nil {
		return domain.VerificationScenario{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !found {
		return domain.VerificationScenario{}, apperr.New(apperr.CodeScenarioNotFound)
	}

	scenario, err := existing.DuplicateVerificationScenario(uuid.NewString(), time.Now().UTC())
	if err != nil {
		if errors.Is(err, domain.ErrPrimaryKeyRequired) {
			return domain.VerificationScenario{}, apperr.Wrap(apperr.CodePrimaryKeyRequired, err)
		}

		return domain.VerificationScenario{}, apperr.Wrap(apperr.CodeValidationFailed, err)
	}
	if err := u.repository.CreateVerificationScenario(ctx, *activeID, scenario); err != nil {
		return domain.VerificationScenario{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}

	return scenario, nil
}

// アクティブプロファイルのシナリオ更新
func (u *VerificationScenarioUseCase) UpdateVerificationScenario(ctx context.Context, scenarioID string, draft domain.VerificationScenarioDraft) (domain.VerificationScenario, error) {
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return domain.VerificationScenario{}, err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return domain.VerificationScenario{}, apperr.New(apperr.CodeProfileNotFound)
	}
	if states, ok := u.repository.(VerificationWorkspaceStateRepository); ok {
		busy, stateErr := states.IsVerificationScenarioBusy(ctx, *activeID, scenarioID)
		if stateErr != nil {
			return domain.VerificationScenario{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, stateErr)
		}
		if busy {
			return domain.VerificationScenario{}, apperr.New(apperr.CodeScenarioBusy)
		}
	}
	if err := draft.Validate(); err != nil {
		if errors.Is(err, domain.ErrPrimaryKeyRequired) {
			return domain.VerificationScenario{}, apperr.Wrap(apperr.CodePrimaryKeyRequired, err)
		}

		return domain.VerificationScenario{}, apperr.Wrap(apperr.CodeValidationFailed, err)
	}

	existing, found, err := u.repository.GetVerificationScenario(ctx, *activeID, scenarioID)
	if err != nil {
		return domain.VerificationScenario{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !found {
		return domain.VerificationScenario{}, apperr.New(apperr.CodeScenarioNotFound)
	}

	scenario, err := draft.UpdateVerificationScenario(existing, time.Now().UTC())
	if err != nil {
		return domain.VerificationScenario{}, apperr.Wrap(apperr.CodeValidationFailed, err)
	}

	updated, err := u.repository.UpdateVerificationScenario(ctx, *activeID, scenario)
	if err != nil {
		return domain.VerificationScenario{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !updated {
		return domain.VerificationScenario{}, apperr.New(apperr.CodeScenarioNotFound)
	}

	return scenario, nil
}

// 検証シナリオユースケース
type VerificationScenarioUseCase struct {
	profiles   VerificationScenarioProfileRepository
	preview    VerificationRunPreviewRepository
	repository VerificationScenarioRepository
	workspace  VerificationWorkspaceRepository
	execution  VerificationRunExecutionRepository
}

// 検証実行依存付きユースケース生成
func NewVerificationScenarioUseCaseWithExecution(profiles VerificationScenarioProfileRepository, repository VerificationScenarioRepository, preview VerificationRunPreviewRepository, execution VerificationRunExecutionRepository, workspaces ...VerificationWorkspaceRepository) *VerificationScenarioUseCase {
	useCase := NewVerificationScenarioUseCaseWithPreview(profiles, repository, preview, workspaces...)
	useCase.execution = execution

	return useCase
}

// 検証実行可否
func (u *VerificationScenarioUseCase) CanRunVerificationScenario() bool { return u.execution != nil }

// 検証シナリオユースケース生成
func NewVerificationScenarioUseCase(profiles VerificationScenarioProfileRepository, repository VerificationScenarioRepository, workspaces ...VerificationWorkspaceRepository) *VerificationScenarioUseCase {
	var workspace VerificationWorkspaceRepository
	if len(workspaces) > 0 {
		workspace = workspaces[0]
	}

	return &VerificationScenarioUseCase{profiles: profiles, repository: repository, workspace: workspace}
}

// プレビュー対応検証シナリオユースケース生成
func NewVerificationScenarioUseCaseWithPreview(profiles VerificationScenarioProfileRepository, repository VerificationScenarioRepository, preview VerificationRunPreviewRepository, workspaces ...VerificationWorkspaceRepository) *VerificationScenarioUseCase {
	useCase := NewVerificationScenarioUseCase(profiles, repository, workspaces...)
	useCase.preview = preview

	return useCase
}

// アクティブプロファイル取得
func activeProfile(profiles []domain.Profile, profileID string) domain.Profile {
	for _, profile := range profiles {
		if profile.ID == profileID {
			return profile
		}
	}

	return domain.Profile{}
}

// 検証先内部名生成
func verificationWorkspaceName(profileID, scenarioID string) string {
	digest := sha256.Sum256([]byte(profileID + "\x00" + scenarioID))

	return "db_checker_v_" + hex.EncodeToString(digest[:24])
}

// アクティブプロファイルのシナリオ一覧取得
func (u *VerificationScenarioUseCase) ListVerificationScenarios(ctx context.Context) ([]domain.VerificationScenarioSummary, error) {
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return nil, err
	}
	if activeID == nil {
		return nil, apperr.New(apperr.CodeProfileNotFound)
	}
	if !containsVerificationScenarioProfile(profiles, *activeID) {
		return nil, apperr.New(apperr.CodeProfileNotFound)
	}

	scenarios, err := u.repository.ListVerificationScenarios(ctx, *activeID)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}

	return scenarios, nil
}

// 検証実行履歴一覧取得
func (u *VerificationScenarioUseCase) ListVerificationRuns(ctx context.Context, scenarioID string) ([]domain.VerificationRunSummary, error) {
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return nil, err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return nil, apperr.New(apperr.CodeProfileNotFound)
	}

	_, found, err := u.repository.GetVerificationScenario(ctx, *activeID, scenarioID)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !found {
		return nil, apperr.New(apperr.CodeScenarioNotFound)
	}

	runs, err := u.repository.ListVerificationRuns(ctx, *activeID, scenarioID)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}

	return runs, nil
}

// 検証実行詳細取得
func (u *VerificationScenarioUseCase) GetVerificationRun(ctx context.Context, runID string) (domain.VerificationRun, error) {
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return domain.VerificationRun{}, err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return domain.VerificationRun{}, apperr.New(apperr.CodeProfileNotFound)
	}
	results, ok := u.repository.(VerificationRunResultRepository)
	if !ok {
		return domain.VerificationRun{}, apperr.New(apperr.CodeScenarioStoreFailed)
	}

	run, found, err := results.GetVerificationRun(ctx, *activeID, runID)
	if err != nil {
		return domain.VerificationRun{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !found {
		return domain.VerificationRun{}, apperr.New(apperr.CodeScenarioNotFound)
	}

	return run, nil
}

// 検証実行比較取得
func (u *VerificationScenarioUseCase) CompareVerificationRuns(ctx context.Context, baseRunID, comparisonRunID string) (domain.VerificationRunComparison, error) {
	if baseRunID == "" || comparisonRunID == "" || baseRunID == comparisonRunID {
		return domain.VerificationRunComparison{}, apperr.New(apperr.CodeValidationFailed)
	}

	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return domain.VerificationRunComparison{}, err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return domain.VerificationRunComparison{}, apperr.New(apperr.CodeProfileNotFound)
	}
	results, ok := u.repository.(VerificationRunResultRepository)
	if !ok {
		return domain.VerificationRunComparison{}, apperr.New(apperr.CodeScenarioStoreFailed)
	}

	base, found, err := results.GetVerificationRun(ctx, *activeID, baseRunID)
	if err != nil {
		return domain.VerificationRunComparison{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !found {
		return domain.VerificationRunComparison{}, apperr.New(apperr.CodeScenarioNotFound)
	}
	comparison, found, err := results.GetVerificationRun(ctx, *activeID, comparisonRunID)
	if err != nil {
		return domain.VerificationRunComparison{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !found {
		return domain.VerificationRunComparison{}, apperr.New(apperr.CodeScenarioNotFound)
	}

	result, err := domain.CompareVerificationRuns(base, comparison)
	if err != nil {
		return domain.VerificationRunComparison{}, apperr.Wrap(apperr.CodeValidationFailed, err)
	}

	return result, nil
}

// 検証実行結果保存
func (u *VerificationScenarioUseCase) SaveVerificationRunResult(ctx context.Context, run domain.VerificationRun) error {
	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return apperr.New(apperr.CodeProfileNotFound)
	}
	if run.RunID == "" || run.ScenarioID == "" {
		return apperr.New(apperr.CodeValidationFailed)
	}
	results, ok := u.repository.(VerificationRunResultRepository)
	if !ok {
		return apperr.New(apperr.CodeScenarioStoreFailed)
	}

	saved, err := results.SaveVerificationRunResult(ctx, *activeID, run)
	if err != nil {
		return apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
	}
	if !saved {
		return apperr.New(apperr.CodeScenarioNotFound)
	}

	return nil
}

// 検証実行プレビュー取得
func (u *VerificationScenarioUseCase) PreviewVerificationRun(ctx context.Context, scenarioID string, draft *domain.VerificationScenarioDraft) (domain.VerificationRunPreview, error) {
	if (scenarioID == "") == (draft == nil) {
		return domain.VerificationRunPreview{}, apperr.New(apperr.CodeValidationFailed)
	}
	if u.preview == nil {
		return domain.VerificationRunPreview{}, apperr.New(apperr.CodeSchemaLoadFailed)
	}

	profiles, activeID, err := u.profiles.LoadProfiles()
	if err != nil {
		return domain.VerificationRunPreview{}, err
	}
	if activeID == nil || !containsVerificationScenarioProfile(profiles, *activeID) {
		return domain.VerificationRunPreview{}, apperr.New(apperr.CodeProfileNotFound)
	}

	profile := activeProfile(profiles, *activeID)
	var previewDraft domain.VerificationScenarioDraft
	if draft != nil {
		if err := draft.Validate(); err != nil {
			return domain.VerificationRunPreview{}, previewValidationError(err)
		}
		previewDraft = *draft
	} else {
		scenario, found, err := u.repository.GetVerificationScenario(ctx, *activeID, scenarioID)
		if err != nil {
			return domain.VerificationRunPreview{}, apperr.Wrap(apperr.CodeScenarioStoreFailed, err)
		}
		if !found {
			return domain.VerificationRunPreview{}, apperr.New(apperr.CodeScenarioNotFound)
		}
		previewDraft, err = domain.NewVerificationScenarioDraft(scenario.Name, scenario.PrimaryTable, scenario.Definition)
		if err != nil {
			return domain.VerificationRunPreview{}, previewValidationError(err)
		}
	}

	credential, found, err := u.preview.GetCredential(profile.ID)
	if err != nil {
		return domain.VerificationRunPreview{}, apperr.Wrap(apperr.CodeCredentialUnavailable, err)
	}
	if !found {
		return domain.VerificationRunPreview{}, apperr.New(apperr.CodeCredentialUnavailable)
	}

	schema, err := u.preview.InspectSchema(ctx, profile, credential)
	if err != nil {
		return domain.VerificationRunPreview{}, apperr.Wrap(apperr.CodeSchemaLoadFailed, err)
	}
	if err := schema.Validate(schemaNamespace(profile)); err != nil {
		return domain.VerificationRunPreview{}, apperr.Wrap(apperr.CodeSchemaLoadFailed, err)
	}

	return domain.PreviewVerificationRun(previewDraft, schema), nil
}

// プレビュー入力エラー変換
func previewValidationError(err error) error {
	if errors.Is(err, domain.ErrPrimaryKeyRequired) {
		return apperr.Wrap(apperr.CodePrimaryKeyRequired, err)
	}

	return apperr.Wrap(apperr.CodeValidationFailed, err)
}

// シナリオ用プロファイル存在判定
func containsVerificationScenarioProfile(profiles []domain.Profile, profileID string) bool {
	for _, profile := range profiles {
		if profile.ID == profileID {
			return true
		}
	}

	return false
}
