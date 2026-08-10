package wails

import (
	"context"
	"log/slog"

	"github.com/yukihito-jokyu/DB-checker/internal/domain"
	apperr "github.com/yukihito-jokyu/DB-checker/internal/errors"
)

// ワークスペースSQL実行
func (h *AppHandler) ExecuteWorkspaceSQL(request ExecuteWorkspaceSQLRequest) Response[SQLExecutionResponse] {
	h.logger.Info(context.Background(), "workspace SQL execution requested", slog.String("operation", "workspace_sql_execute"))
	if h.workspaceSQL == nil {
		err := apperr.New(apperr.CodeSQLExecutionFailed)
		h.logFailureWithCode("workspace SQL execution failed", "workspace_sql_execute", err)

		return Fail[SQLExecutionResponse](err)
	}
	result, err := h.workspaceSQL.ExecuteSQL(context.Background(), request.SQL)
	if err != nil {
		h.logFailureWithCode("workspace SQL execution failed", "workspace_sql_execute", err)

		return Fail[SQLExecutionResponse](err)
	}

	return OK(SQLExecutionResponse{Columns: result.Columns, Rows: result.Rows, AffectedRows: result.AffectedRows, ElapsedMilliseconds: result.ElapsedMS, Truncated: result.Truncated})
}

// ワークスペース実行計画取得
func (h *AppHandler) ExplainWorkspaceSQL(request ExecuteWorkspaceSQLRequest) Response[ExecutionPlanResponse] {
	h.logger.Info(context.Background(), "workspace SQL explanation requested", slog.String("operation", "workspace_sql_explain"))
	if h.workspaceSQL == nil {
		err := apperr.New(apperr.CodePlanLoadFailed)
		h.logFailureWithCode("workspace SQL explanation failed", "workspace_sql_explain", err)

		return Fail[ExecutionPlanResponse](err)
	}
	plan, err := h.workspaceSQL.ExplainSQL(context.Background(), request.SQL)
	if err != nil {
		h.logFailureWithCode("workspace SQL explanation failed", "workspace_sql_explain", err)

		return Fail[ExecutionPlanResponse](err)
	}

	return OK(executionPlanResponse(plan))
}

// 実行計画レスポンス変換
func executionPlanResponse(plan domain.ExecutionPlan) ExecutionPlanResponse {
	response := ExecutionPlanResponse{RawPlan: plan.RawPlan}
	for _, node := range plan.Nodes {
		response.Nodes = append(response.Nodes, executionPlanNodeResponse(node))
	}

	return response
}

// 実行計画ノードレスポンス変換
func executionPlanNodeResponse(node domain.ExecutionPlanNode) ExecutionPlanNodeResponse {
	response := ExecutionPlanNodeResponse{
		NodeType:      node.NodeType,
		TableName:     node.TableName,
		IndexName:     node.IndexName,
		EstimatedRows: node.EstimatedRows,
		ActualRows:    node.ActualRows,
		EstimatedCost: node.EstimatedCost,
		ActualTimeMS:  node.ActualTimeMS,
	}
	for _, child := range node.Children {
		response.Children = append(response.Children, executionPlanNodeResponse(child))
	}

	return response
}
