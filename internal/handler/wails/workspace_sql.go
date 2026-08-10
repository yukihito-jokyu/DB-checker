package wails

import (
	"context"
	"log/slog"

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
