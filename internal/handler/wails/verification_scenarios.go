package wails

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/yukihito-jokyu/DB-checker/internal/domain"
	apperr "github.com/yukihito-jokyu/DB-checker/internal/errors"
)

const verificationRunFailedEventMessage = "検証シナリオの実行に失敗しました"

// 検証シナリオ作成
func (h *AppHandler) CreateVerificationScenario(request CreateVerificationScenarioRequest) Response[VerificationScenarioResponse] {
	h.logger.Info(context.Background(), "verification scenario create requested", slog.String("operation", "verification_scenario_create"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification scenario create failed", "verification_scenario_create", err)

		return Fail[VerificationScenarioResponse](err)
	}

	draft, err := domain.NewVerificationScenarioDraft(request.Name, request.PrimaryTable, request.Definition)
	if err != nil {
		if errors.Is(err, domain.ErrPrimaryKeyRequired) {
			err = apperr.Wrap(apperr.CodePrimaryKeyRequired, err)
		} else {
			err = apperr.Wrap(apperr.CodeValidationFailed, err)
		}
		h.logFailureWithCode("verification scenario create failed", "verification_scenario_create", err)

		return Fail[VerificationScenarioResponse](err)
	}

	scenario, err := h.verificationScenarios.CreateVerificationScenario(context.Background(), draft)
	if err != nil {
		h.logFailureWithCode("verification scenario create failed", "verification_scenario_create", err)

		return Fail[VerificationScenarioResponse](err)
	}

	return OK(verificationScenarioResponse(scenario))
}

// 検証シナリオ更新
func (h *AppHandler) UpdateVerificationScenario(request UpdateVerificationScenarioRequest) Response[VerificationScenarioResponse] {
	h.logger.Info(context.Background(), "verification scenario update requested", slog.String("operation", "verification_scenario_update"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification scenario update failed", "verification_scenario_update", err)

		return Fail[VerificationScenarioResponse](err)
	}

	draft, err := domain.NewVerificationScenarioDraft(request.Name, request.PrimaryTable, request.Definition)
	if err != nil {
		if errors.Is(err, domain.ErrPrimaryKeyRequired) {
			err = apperr.Wrap(apperr.CodePrimaryKeyRequired, err)
		} else {
			err = apperr.Wrap(apperr.CodeValidationFailed, err)
		}
		h.logFailureWithCode("verification scenario update failed", "verification_scenario_update", err)

		return Fail[VerificationScenarioResponse](err)
	}

	scenario, err := h.verificationScenarios.UpdateVerificationScenario(context.Background(), request.ScenarioID, draft)
	if err != nil {
		h.logFailureWithCode("verification scenario update failed", "verification_scenario_update", err)

		return Fail[VerificationScenarioResponse](err)
	}

	return OK(verificationScenarioResponse(scenario))
}

// 検証シナリオ削除
func (h *AppHandler) DeleteVerificationScenario(request DeleteVerificationScenarioRequest) Response[DeleteScenarioResponse] {
	h.logger.Info(context.Background(), "verification scenario delete requested", slog.String("operation", "verification_scenario_delete"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification scenario delete failed", "verification_scenario_delete", err)

		return Fail[DeleteScenarioResponse](err)
	}

	workspaceRemoved, err := h.verificationScenarios.DeleteVerificationScenario(context.Background(), request.ScenarioID, request.RemoveWorkspace)
	if err != nil {
		h.logFailureWithCode("verification scenario delete failed", "verification_scenario_delete", err)

		return Fail[DeleteScenarioResponse](err)
	}

	return OK(DeleteScenarioResponse{ScenarioID: request.ScenarioID, WorkspaceRemoved: workspaceRemoved})
}

// 検証実行プレビュー取得
func (h *AppHandler) PreviewVerificationRun(request PreviewVerificationRunRequest) Response[VerificationRunPreviewResponse] {
	h.logger.Info(context.Background(), "verification run preview requested", slog.String("operation", "verification_run_preview"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification run preview failed", "verification_run_preview", err)

		return Fail[VerificationRunPreviewResponse](err)
	}
	if (request.ScenarioID == "") == (request.Draft == nil) {
		err := apperr.New(apperr.CodeValidationFailed)
		h.logFailureWithCode("verification run preview failed", "verification_run_preview", err)

		return Fail[VerificationRunPreviewResponse](err)
	}

	var draft *domain.VerificationScenarioDraft
	if request.Draft != nil {
		value, err := domain.NewVerificationScenarioDraft(request.Draft.Name, request.Draft.PrimaryTable, request.Draft.Definition)
		if err != nil {
			if errors.Is(err, domain.ErrPrimaryKeyRequired) {
				err = apperr.Wrap(apperr.CodePrimaryKeyRequired, err)
			} else {
				err = apperr.Wrap(apperr.CodeValidationFailed, err)
			}
			h.logFailureWithCode("verification run preview failed", "verification_run_preview", err)

			return Fail[VerificationRunPreviewResponse](err)
		}
		draft = &value
	}

	preview, err := h.verificationScenarios.PreviewVerificationRun(context.Background(), request.ScenarioID, draft)
	if err != nil {
		h.logFailureWithCode("verification run preview failed", "verification_run_preview", err)

		return Fail[VerificationRunPreviewResponse](err)
	}

	return OK(verificationRunPreviewResponse(preview))
}

// 検証ワークスペース開始
func (h *AppHandler) EnterVerificationWorkspace(scenarioID string) Response[VerificationWorkspaceResponse] {
	h.logger.Info(context.Background(), "verification workspace enter requested", slog.String("operation", "verification_workspace_enter"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification workspace enter failed", "verification_workspace_enter", err)

		return Fail[VerificationWorkspaceResponse](err)
	}
	name, err := h.verificationScenarios.EnterVerificationWorkspace(context.Background(), scenarioID)
	if err != nil {
		h.logFailureWithCode("verification workspace enter failed", "verification_workspace_enter", err)

		return Fail[VerificationWorkspaceResponse](err)
	}

	return OK(VerificationWorkspaceResponse{ScenarioID: &scenarioID, WorkspaceName: &name, Mode: "test"})
}

// 現在の検証ワークスペース取得
func (h *AppHandler) GetVerificationWorkspace() Response[VerificationWorkspaceResponse] {
	h.logger.Debug(context.Background(), "verification workspace requested", slog.String("operation", "verification_workspace_get"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification workspace get failed", "verification_workspace_get", err)

		return Fail[VerificationWorkspaceResponse](err)
	}

	workspace, err := h.verificationScenarios.GetVerificationWorkspace(context.Background())
	if err != nil {
		h.logFailureWithCode("verification workspace get failed", "verification_workspace_get", err)

		return Fail[VerificationWorkspaceResponse](err)
	}

	return OK(VerificationWorkspaceResponse{Mode: workspace.Mode, ScenarioID: workspace.ScenarioID, WorkspaceName: workspace.WorkspaceName, RunID: workspace.RunID, RunState: workspace.RunState})
}

// 検証ワークスペース終了
func (h *AppHandler) ExitVerificationWorkspace() Response[VerificationWorkspaceResponse] {
	h.logger.Info(context.Background(), "verification workspace exit requested", slog.String("operation", "verification_workspace_exit"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification workspace exit failed", "verification_workspace_exit", err)

		return Fail[VerificationWorkspaceResponse](err)
	}
	workspace, err := h.verificationScenarios.ExitVerificationWorkspace(context.Background())
	if err != nil {
		h.logFailureWithCode("verification workspace exit failed", "verification_workspace_exit", err)

		return Fail[VerificationWorkspaceResponse](err)
	}

	return OK(VerificationWorkspaceResponse{Mode: workspace.Mode, ScenarioID: workspace.ScenarioID, WorkspaceName: workspace.WorkspaceName, RunID: workspace.RunID, RunState: workspace.RunState})
}

// 検証実行状態作成
func (h *AppHandler) PrepareVerificationRun(request PrepareVerificationRunRequest) Response[struct{}] {
	h.logger.Info(context.Background(), "verification run prepare requested", slog.String("operation", "verification_run_prepare"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification run prepare failed", "verification_run_prepare", err)

		return Fail[struct{}](err)
	}
	if err := h.verificationScenarios.PrepareVerificationRun(context.Background(), request.ScenarioID, request.RunID); err != nil {
		h.logFailureWithCode("verification run prepare failed", "verification_run_prepare", err)

		return Fail[struct{}](err)
	}

	return OK(struct{}{})
}

// 検証実行開始受付
func (h *AppHandler) StartVerificationRun(scenarioID string) Response[StartVerificationRunResponse] {
	h.logger.Info(context.Background(), "verification run start requested", slog.String("operation", "verification_run_start"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification run start failed", "verification_run_start", err)

		return Fail[StartVerificationRunResponse](err)
	}

	runID, err := h.verificationScenarios.StartVerificationRun(context.Background(), scenarioID)
	if err != nil {
		h.logFailureWithCode("verification run start failed", "verification_run_start", err)

		return Fail[StartVerificationRunResponse](err)
	}
	h.emitEvent("verification:run:started", VerificationRunStartedEvent{
		RunID:      runID,
		ScenarioID: scenarioID,
		Phase:      "prepared",
	})
	if h.verificationScenarios.CanRunVerificationScenario() {
		ctx, cancel := context.WithCancel(context.Background())
		h.verificationRunMu.Lock()
		h.verificationRunCancel[runID] = cancel
		h.verificationRunMu.Unlock()
		go func() {
			defer cancel()
			h.runVerificationScenario(ctx, scenarioID, runID)
		}()
	}

	return OK(StartVerificationRunResponse{RunID: runID})
}

// 検証実行進捗イベント発行
func (h *AppHandler) emitVerificationRunProgress(event VerificationRunProgressEvent) {
	h.emitEvent("verification:run:progress", event)
}

// 検証実行非同期処理
func (h *AppHandler) runVerificationScenario(ctx context.Context, scenarioID, runID string) {
	defer func() {
		h.verificationRunMu.Lock()
		delete(h.verificationRunCancel, runID)
		h.verificationRunMu.Unlock()
	}()
	run, err := h.verificationScenarios.RunVerificationScenario(ctx, scenarioID, runID, func(count domain.VerificationRunPhaseCount) {
		h.emitVerificationRunProgress(VerificationRunProgressEvent{RunID: runID, ScenarioID: scenarioID, Phase: count.Phase, Completed: count.Completed, Total: count.Total, Succeeded: count.Succeeded, Failed: count.Failed})
	})
	h.emitVerificationRunTerminal(run, err)
}

// 検証実行終端イベント発行
func (h *AppHandler) emitVerificationRunTerminal(run domain.VerificationRun, err error) {
	if run.State == "" {
		if err != nil {
			h.logFailureWithCode("verification run terminal persistence failed", "verification_run_terminal", err)
		}

		return
	}
	if run.State == "succeeded" {
		h.emitEvent("verification:run:completed", VerificationRunCompletedEvent{RunID: run.RunID, ScenarioID: run.ScenarioID})

		return
	}
	if run.State == "failed" {
		h.emitEvent("verification:run:failed", VerificationRunFailedEvent{
			RunID:      run.RunID,
			ScenarioID: run.ScenarioID,
			Error: VerificationRunFailedEventError{
				Code:    string(apperr.CodeVerificationRunFailed),
				Message: verificationRunFailedEventMessage,
			},
		})

		return
	}
	if run.State == "canceled" {
		h.emitEvent("verification:run:canceled", VerificationRunCanceledEvent{RunID: run.RunID, ScenarioID: run.ScenarioID})

		return
	}

	h.emitEvent("verification:run:"+run.State, VerificationRunTerminalEvent{RunID: run.RunID, ScenarioID: run.ScenarioID, State: run.State})
}

// 検証実行中断受付
func (h *AppHandler) CancelVerificationRun(runID string) Response[CancelVerificationRunResponse] {
	h.logger.Info(context.Background(), "verification run cancel requested", slog.String("operation", "verification_run_cancel"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification run cancel failed", "verification_run_cancel", err)

		return Fail[CancelVerificationRunResponse](err)
	}
	if err := h.verificationScenarios.CancelVerificationRun(context.Background(), runID); err != nil {
		h.logFailureWithCode("verification run cancel failed", "verification_run_cancel", err)

		return Fail[CancelVerificationRunResponse](err)
	}
	h.verificationRunMu.Lock()
	if cancel, found := h.verificationRunCancel[runID]; found {
		cancel()
	}
	h.verificationRunMu.Unlock()

	return OK(CancelVerificationRunResponse{RunID: runID, State: "canceling"})
}

// 検証実行状態更新
func (h *AppHandler) UpdateVerificationRunState(request UpdateVerificationRunStateRequest) Response[struct{}] {
	h.logger.Info(context.Background(), "verification run state update requested", slog.String("operation", "verification_run_state_update"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification run state update failed", "verification_run_state_update", err)

		return Fail[struct{}](err)
	}
	if err := h.verificationScenarios.UpdateVerificationRunState(context.Background(), request.RunID, request.State); err != nil {
		h.logFailureWithCode("verification run state update failed", "verification_run_state_update", err)

		return Fail[struct{}](err)
	}

	return OK(struct{}{})
}

// 検証シナリオ一覧取得
func (h *AppHandler) ListVerificationScenarios() Response[[]VerificationScenarioSummaryResponse] {
	h.logger.Info(context.Background(), "verification scenarios requested", slog.String("operation", "verification_scenarios_list"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification scenarios list failed", "verification_scenarios_list", err)

		return Fail[[]VerificationScenarioSummaryResponse](err)
	}

	scenarios, err := h.verificationScenarios.ListVerificationScenarios(context.Background())
	if err != nil {
		h.logFailureWithCode("verification scenarios list failed", "verification_scenarios_list", err)

		return Fail[[]VerificationScenarioSummaryResponse](err)
	}

	responses := make([]VerificationScenarioSummaryResponse, 0, len(scenarios))
	for _, scenario := range scenarios {
		responses = append(responses, VerificationScenarioSummaryResponse{
			ID:           scenario.ID,
			Name:         scenario.Name,
			PrimaryTable: scenario.PrimaryTable,
			UpdatedAt:    scenario.UpdatedAt.UTC().Format(time.RFC3339Nano),
		})
	}

	return OK(responses)
}

// 検証実行履歴一覧取得
func (h *AppHandler) ListVerificationRuns(scenarioID string) Response[[]VerificationRunSummaryResponse] {
	h.logger.Info(context.Background(), "verification runs requested", slog.String("operation", "verification_runs_list"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification runs list failed", "verification_runs_list", err)

		return Fail[[]VerificationRunSummaryResponse](err)
	}

	runs, err := h.verificationScenarios.ListVerificationRuns(context.Background(), scenarioID)
	if err != nil {
		h.logFailureWithCode("verification runs list failed", "verification_runs_list", err)

		return Fail[[]VerificationRunSummaryResponse](err)
	}

	responses := make([]VerificationRunSummaryResponse, 0, len(runs))
	for _, run := range runs {
		responses = append(responses, VerificationRunSummaryResponse{RunID: run.RunID, State: run.State})
	}

	return OK(responses)
}

// 検証実行詳細取得
func (h *AppHandler) GetVerificationRun(runID string) Response[VerificationRunResponse] {
	h.logger.Info(context.Background(), "verification run requested", slog.String("operation", "verification_run_get"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification run get failed", "verification_run_get", err)

		return Fail[VerificationRunResponse](err)
	}

	run, err := h.verificationScenarios.GetVerificationRun(context.Background(), runID)
	if err != nil {
		h.logFailureWithCode("verification run get failed", "verification_run_get", err)

		return Fail[VerificationRunResponse](err)
	}

	return OK(verificationRunResponse(run))
}

// 検証実行比較
func (h *AppHandler) CompareVerificationRuns(request CompareVerificationRunsRequest) Response[VerificationRunComparisonResponse] {
	h.logger.Info(context.Background(), "verification runs comparison requested", slog.String("operation", "verification_runs_compare"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification runs comparison failed", "verification_runs_compare", err)

		return Fail[VerificationRunComparisonResponse](err)
	}

	comparison, err := h.verificationScenarios.CompareVerificationRuns(context.Background(), request.BaseRunID, request.ComparisonRunID)
	if err != nil {
		h.logFailureWithCode("verification runs comparison failed", "verification_runs_compare", err)

		return Fail[VerificationRunComparisonResponse](err)
	}

	return OK(verificationRunComparisonResponse(comparison))
}

// 検証シナリオ詳細取得
func (h *AppHandler) GetVerificationScenario(scenarioID string) Response[VerificationScenarioResponse] {
	h.logger.Info(context.Background(), "verification scenario requested", slog.String("operation", "verification_scenario_get"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification scenario get failed", "verification_scenario_get", err)

		return Fail[VerificationScenarioResponse](err)
	}

	scenario, err := h.verificationScenarios.GetVerificationScenario(context.Background(), scenarioID)
	if err != nil {
		h.logFailureWithCode("verification scenario get failed", "verification_scenario_get", err)

		return Fail[VerificationScenarioResponse](err)
	}

	return OK(verificationScenarioResponse(scenario))
}

// 検証シナリオ複製
func (h *AppHandler) DuplicateVerificationScenario(scenarioID string) Response[VerificationScenarioResponse] {
	h.logger.Info(context.Background(), "verification scenario duplicate requested", slog.String("operation", "verification_scenario_duplicate"))
	if h.verificationScenarios == nil {
		err := apperr.New(apperr.CodeScenarioStoreFailed)
		h.logFailureWithCode("verification scenario duplicate failed", "verification_scenario_duplicate", err)

		return Fail[VerificationScenarioResponse](err)
	}

	scenario, err := h.verificationScenarios.DuplicateVerificationScenario(context.Background(), scenarioID)
	if err != nil {
		h.logFailureWithCode("verification scenario duplicate failed", "verification_scenario_duplicate", err)

		return Fail[VerificationScenarioResponse](err)
	}

	return OK(verificationScenarioResponse(scenario))
}

// 検証シナリオ応答変換
func verificationScenarioResponse(scenario domain.VerificationScenario) VerificationScenarioResponse {
	return VerificationScenarioResponse{
		ID:            scenario.ID,
		Name:          scenario.Name,
		PrimaryTable:  scenario.PrimaryTable,
		Definition:    scenario.Definition,
		WorkspaceName: scenario.WorkspaceName,
		CreatedAt:     scenario.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:     scenario.UpdatedAt.UTC().Format(time.RFC3339Nano),
		LatestRun:     nil,
	}
}

// 検証実行プレビュー応答変換
func verificationRunPreviewResponse(preview domain.VerificationRunPreview) VerificationRunPreviewResponse {
	return VerificationRunPreviewResponse{
		Ready:       preview.Ready,
		InsertOrder: verificationRunPreviewTablesResponse(preview.InsertOrder),
		DeleteOrder: verificationRunPreviewTablesResponse(preview.DeleteOrder),
		Warnings:    preview.Warnings,
	}
}

// 検証実行プレビューテーブル応答変換
func verificationRunPreviewTablesResponse(tables []domain.VerificationRunPreviewTable) []VerificationRunPreviewTableResponse {
	responses := make([]VerificationRunPreviewTableResponse, 0, len(tables))
	for _, table := range tables {
		responses = append(responses, VerificationRunPreviewTableResponse{
			Name:               table.Name,
			RowCount:           table.RowCount,
			AutomaticallyAdded: table.AutomaticallyAdded,
			GeneratedColumns:   append([]string{}, table.GeneratedColumns...),
		})
	}

	return responses
}

// 検証実行詳細応答変換
func verificationRunResponse(run domain.VerificationRun) VerificationRunResponse {
	response := VerificationRunResponse{RunID: run.RunID, ScenarioID: run.ScenarioID, State: run.State, PhaseCounts: make([]VerificationRunPhaseCountResponse, 0, len(run.PhaseCounts)), Measurements: make([]VerificationRunMeasurementResponse, 0, len(run.Measurements)), Observations: make([]VerificationRunObservationResponse, 0, len(run.Observations)), PlanSummaries: make([]VerificationRunPlanSummaryResponse, 0, len(run.PlanSummaries))}
	for _, value := range run.PhaseCounts {
		response.PhaseCounts = append(response.PhaseCounts, VerificationRunPhaseCountResponse{Phase: value.Phase, Completed: value.Completed, Total: value.Total, Succeeded: value.Succeeded, Failed: value.Failed})
	}
	for _, value := range run.Measurements {
		response.Measurements = append(response.Measurements, VerificationRunMeasurementResponse{Name: value.Name, ElapsedMilliseconds: value.ElapsedMilliseconds, RowCount: value.RowCount, Failed: value.Failed})
	}
	for _, value := range run.Observations {
		response.Observations = append(response.Observations, VerificationRunObservationResponse{Kind: value.Kind, Message: value.Message})
	}
	for _, value := range run.PlanSummaries {
		response.PlanSummaries = append(response.PlanSummaries, VerificationRunPlanSummaryResponse{Operation: value.Operation, NodeType: value.NodeType, EstimatedRows: value.EstimatedRows, ActualRows: value.ActualRows, UsesIndex: value.UsesIndex})
	}

	return response
}

// 検証実行比較応答変換
func verificationRunComparisonResponse(comparison domain.VerificationRunComparison) VerificationRunComparisonResponse {
	return VerificationRunComparisonResponse{
		Base:       verificationRunComparisonValueResponse(comparison.Base),
		Comparison: verificationRunComparisonValueResponse(comparison.Comparison),
		Difference: VerificationRunComparisonDifferenceResponse{InsertedRows: comparison.Difference.InsertedRows, ElapsedMilliseconds: comparison.Difference.ElapsedMilliseconds, Throughput: comparison.Difference.Throughput},
	}
}

// 検証実行比較値応答変換
func verificationRunComparisonValueResponse(value domain.VerificationRunComparisonValue) VerificationRunComparisonValueResponse {
	response := VerificationRunComparisonValueResponse{
		RunID:               value.RunID,
		InsertedRows:        value.InsertedRows,
		ElapsedMilliseconds: value.ElapsedMilliseconds,
		Throughput:          value.Throughput,
		Observations:        make([]VerificationRunObservationResponse, 0, len(value.Observations)),
	}
	for _, observation := range value.Observations {
		response.Observations = append(response.Observations, VerificationRunObservationResponse{Kind: observation.Kind, Message: observation.Message})
	}

	return response
}
