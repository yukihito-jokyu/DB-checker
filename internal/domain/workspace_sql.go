package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"

	pg_query "github.com/pganalyze/pg_query_go/v6"
	"github.com/xwb1989/sqlparser"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

var ErrWorkspaceSQLRejected = errors.New("workspace SQL rejected")
var ErrLocalDatabaseRequired = errors.New("local database required")

type WorkspaceSQLKind string

const (
	WorkspaceSQLSelect WorkspaceSQLKind = "select"
	WorkspaceSQLInsert WorkspaceSQLKind = "insert"
	WorkspaceSQLUpdate WorkspaceSQLKind = "update"
	WorkspaceSQLDelete WorkspaceSQLKind = "delete"
)

// ワークスペースSQL実行結果
type WorkspaceSQLResult struct {
	Columns      []string
	Rows         [][]any
	AffectedRows int64
	ElapsedMS    int64
	Truncated    bool
}

// 実行計画
type ExecutionPlan struct {
	Nodes   []ExecutionPlanNode
	RawPlan string
}

// 実行計画ノード
type ExecutionPlanNode struct {
	NodeType      string
	TableName     string
	IndexName     *string
	EstimatedRows *float64
	ActualRows    *float64
	EstimatedCost *float64
	ActualTimeMS  *float64
	Children      []ExecutionPlanNode
}

// ワークスペースSQL検証
func ValidateWorkspaceSQL(dbType DBType, query, namespace string) (WorkspaceSQLKind, error) {
	if query == "" {
		return "", ErrWorkspaceSQLRejected
	}
	if dbType == DBTypePostgres {
		parsed, err := pg_query.Parse(query)
		if err != nil || len(parsed.GetStmts()) != 1 {
			return "", ErrWorkspaceSQLRejected
		}

		return validatePostgresWorkspaceSQL(parsed.GetStmts()[0].GetStmt(), namespace)
	}
	statement, err := sqlparser.Parse(query)
	if err != nil {
		return "", ErrWorkspaceSQLRejected
	}
	var kind WorkspaceSQLKind
	switch statement.(type) {
	case *sqlparser.Select, *sqlparser.Union:
		kind = WorkspaceSQLSelect
	case *sqlparser.Insert:
		kind = WorkspaceSQLInsert
	case *sqlparser.Update:
		kind = WorkspaceSQLUpdate
	case *sqlparser.Delete:
		kind = WorkspaceSQLDelete
	default:
		return "", ErrWorkspaceSQLRejected
	}
	if err := sqlparser.Walk(func(node sqlparser.SQLNode) (bool, error) {
		if function, ok := node.(*sqlparser.FuncExpr); ok && !function.Qualifier.IsEmpty() && function.Qualifier.String() != namespace {
			return false, ErrWorkspaceSQLRejected
		}
		table, ok := node.(sqlparser.TableName)
		if !ok || table.Qualifier.IsEmpty() {
			return true, nil
		}
		if table.Qualifier.String() != namespace {
			return false, ErrWorkspaceSQLRejected
		}

		return true, nil
	}, statement); err != nil {
		return "", ErrWorkspaceSQLRejected
	}

	return kind, nil
}

// ワークスペース実行計画SQL検証
func ValidateWorkspaceExplainSQL(dbType DBType, query, namespace string) error {
	kind, err := ValidateWorkspaceSQL(dbType, query, namespace)
	if err != nil || kind != WorkspaceSQLSelect {
		return ErrWorkspaceSQLRejected
	}

	return nil
}

// 実行計画正規化
func NormalizeExecutionPlan(dbType DBType, rawPlan string) (ExecutionPlan, error) {
	if rawPlan == "" {
		return ExecutionPlan{}, errors.New("empty execution plan")
	}
	if dbType == DBTypePostgres {
		return normalizePostgresExecutionPlan(rawPlan)
	}

	return normalizeMySQLExecutionPlan(rawPlan)
}

// PostgreSQL実行計画正規化
func normalizePostgresExecutionPlan(rawPlan string) (ExecutionPlan, error) {
	var values []map[string]any
	if err := json.Unmarshal([]byte(rawPlan), &values); err != nil {
		return ExecutionPlan{}, fmt.Errorf("decode postgres execution plan: %w", err)
	}
	if len(values) != 1 {
		return ExecutionPlan{}, errors.New("postgres execution plan has invalid root count")
	}
	root, ok := values[0]["Plan"].(map[string]any)
	if !ok {
		return ExecutionPlan{}, errors.New("postgres execution plan has no root")
	}

	return ExecutionPlan{Nodes: []ExecutionPlanNode{normalizePostgresExecutionPlanNode(root)}, RawPlan: rawPlan}, nil
}

// PostgreSQL実行計画ノード正規化
func normalizePostgresExecutionPlanNode(value map[string]any) ExecutionPlanNode {
	node := ExecutionPlanNode{
		NodeType:      executionPlanString(value, "Node Type"),
		TableName:     executionPlanString(value, "Relation Name"),
		IndexName:     executionPlanOptionalString(value, "Index Name"),
		EstimatedRows: executionPlanNumber(value, "Plan Rows"),
		ActualRows:    executionPlanNumber(value, "Actual Rows"),
		EstimatedCost: executionPlanNumber(value, "Total Cost"),
		ActualTimeMS:  executionPlanNumber(value, "Actual Total Time"),
	}
	for _, child := range executionPlanMaps(value["Plans"]) {
		node.Children = append(node.Children, normalizePostgresExecutionPlanNode(child))
	}

	return node
}

// MySQL実行計画正規化
func normalizeMySQLExecutionPlan(rawPlan string) (ExecutionPlan, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(rawPlan), &root); err != nil {
		return ExecutionPlan{}, fmt.Errorf("decode mysql execution plan: %w", err)
	}
	queryBlock, ok := root["query_block"].(map[string]any)
	if !ok {
		return ExecutionPlan{}, errors.New("mysql execution plan has no query block")
	}
	nodes := normalizeMySQLExecutionPlanNodes(queryBlock)
	if len(nodes) == 0 {
		return ExecutionPlan{}, errors.New("mysql execution plan has no nodes")
	}

	return ExecutionPlan{Nodes: nodes, RawPlan: rawPlan}, nil
}

// MySQL実行計画ノード正規化
func normalizeMySQLExecutionPlanNodes(value any) []ExecutionPlanNode {
	mapValue, ok := value.(map[string]any)
	if !ok {
		values, ok := value.([]any)
		if !ok {
			return nil
		}
		var nodes []ExecutionPlanNode
		for _, item := range values {
			nodes = append(nodes, normalizeMySQLExecutionPlanNodes(item)...)
		}

		return nodes
	}
	if tableName := executionPlanString(mapValue, "table_name"); tableName != "" {
		node := ExecutionPlanNode{
			NodeType:      executionPlanStringOr(mapValue, "access_type", "table"),
			TableName:     tableName,
			IndexName:     executionPlanOptionalString(mapValue, "key"),
			EstimatedRows: executionPlanNumberOr(mapValue, "rows_examined_per_scan", "rows_produced_per_join"),
			EstimatedCost: executionPlanCost(mapValue),
		}
		for _, key := range mysqlExecutionPlanChildKeys {
			node.Children = append(node.Children, normalizeMySQLExecutionPlanNodes(mapValue[key])...)
		}

		return []ExecutionPlanNode{node}
	}
	if executionPlanString(mapValue, "message") != "" {
		return []ExecutionPlanNode{{NodeType: "message"}}
	}
	var nodes []ExecutionPlanNode
	for _, key := range mysqlExecutionPlanChildKeys {
		nodes = append(nodes, normalizeMySQLExecutionPlanNodes(mapValue[key])...)
	}

	return nodes
}

var mysqlExecutionPlanChildKeys = []string{
	"table",
	"nested_loop",
	"grouping_operation",
	"ordering_operation",
	"duplicates_removal",
	"windowing",
	"materialized_from_subquery",
	"attached_subqueries",
}

// 実行計画文字列取得
func executionPlanString(value map[string]any, key string) string {
	result, _ := value[key].(string)

	return result
}

// 実行計画文字列既定値取得
func executionPlanStringOr(value map[string]any, key, defaultValue string) string {
	if result := executionPlanString(value, key); result != "" {
		return result
	}

	return defaultValue
}

// 実行計画任意文字列取得
func executionPlanOptionalString(value map[string]any, key string) *string {
	result := executionPlanString(value, key)
	if result == "" {
		return nil
	}

	return &result
}

// 実行計画数値取得
func executionPlanNumber(value map[string]any, key string) *float64 {
	switch result := value[key].(type) {
	case float64:
		return &result
	case string:
		parsed, err := strconv.ParseFloat(result, 64)
		if err == nil {
			return &parsed
		}
	}

	return nil
}

// 実行計画代替数値取得
func executionPlanNumberOr(value map[string]any, keys ...string) *float64 {
	for _, key := range keys {
		if result := executionPlanNumber(value, key); result != nil {
			return result
		}
	}

	return nil
}

// MySQL実行計画コスト取得
func executionPlanCost(value map[string]any) *float64 {
	cost, ok := value["cost_info"].(map[string]any)
	if !ok {
		return nil
	}

	return executionPlanNumberOr(cost, "prefix_cost", "query_cost", "read_cost")
}

// 実行計画マップ配列取得
func executionPlanMaps(value any) []map[string]any {
	values, ok := value.([]any)
	if !ok {
		return nil
	}
	result := make([]map[string]any, 0, len(values))
	for _, item := range values {
		mapValue, ok := item.(map[string]any)
		if ok {
			result = append(result, mapValue)
		}
	}

	return result
}

// PostgreSQLワークスペースSQL検証
func validatePostgresWorkspaceSQL(statement *pg_query.Node, namespace string) (WorkspaceSQLKind, error) {
	if statement == nil {
		return "", ErrWorkspaceSQLRejected
	}
	var kind WorkspaceSQLKind
	var root proto.Message
	switch {
	case statement.GetSelectStmt() != nil:
		kind, root = WorkspaceSQLSelect, statement.GetSelectStmt()
	case statement.GetInsertStmt() != nil:
		kind, root = WorkspaceSQLInsert, statement.GetInsertStmt()
	case statement.GetUpdateStmt() != nil:
		kind, root = WorkspaceSQLUpdate, statement.GetUpdateStmt()
	case statement.GetDeleteStmt() != nil:
		kind, root = WorkspaceSQLDelete, statement.GetDeleteStmt()
	default:
		return "", ErrWorkspaceSQLRejected
	}
	if err := walkPostgresWorkspaceSQL(root.ProtoReflect(), namespace, false); err != nil {
		return "", ErrWorkspaceSQLRejected
	}

	return kind, nil
}

// PostgreSQLワークスペースSQL AST走査
func walkPostgresWorkspaceSQL(message protoreflect.Message, namespace string, rejectMutation bool) error {
	if rangeVar, ok := message.Interface().(*pg_query.RangeVar); ok {
		if rangeVar.GetCatalogname() != "" || (rangeVar.GetSchemaname() != "" && rangeVar.GetSchemaname() != namespace) {
			return ErrWorkspaceSQLRejected
		}
	}
	if function, ok := message.Interface().(*pg_query.FuncCall); ok && postgresFunctionNamespace(function) != "" && postgresFunctionNamespace(function) != namespace {
		return ErrWorkspaceSQLRejected
	}
	if selectStmt, ok := message.Interface().(*pg_query.SelectStmt); ok && selectStmt.GetIntoClause() != nil {
		return ErrWorkspaceSQLRejected
	}
	if _, ok := message.Interface().(*pg_query.InsertStmt); ok && rejectMutation {
		return ErrWorkspaceSQLRejected
	}
	if _, ok := message.Interface().(*pg_query.UpdateStmt); ok && rejectMutation {
		return ErrWorkspaceSQLRejected
	}
	if _, ok := message.Interface().(*pg_query.DeleteStmt); ok && rejectMutation {
		return ErrWorkspaceSQLRejected
	}
	var walkErr error
	message.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		walkValue := func(message protoreflect.Message) bool {
			if err := walkPostgresWorkspaceSQL(message, namespace, true); err != nil {
				walkErr = err

				return false
			}

			return true
		}
		if field.IsList() {
			list := value.List()
			for index := 0; index < list.Len(); index++ {
				if !walkValue(list.Get(index).Message()) {
					return false
				}
			}

			return true
		}
		if field.Kind() == protoreflect.MessageKind {
			return walkValue(value.Message())
		}

		return true
	})

	return walkErr
}

// PostgreSQL関数namespace取得
func postgresFunctionNamespace(function *pg_query.FuncCall) string {
	parts := function.GetFuncname()
	if len(parts) < 2 {
		return ""
	}
	if len(parts) != 2 {
		return "\x00"
	}

	return parts[len(parts)-2].GetString_().GetSval()
}

// ローカルDB接続先判定
func IsLocalDatabaseHost(host string) bool {
	ip := net.ParseIP(host)

	return ip != nil && ip.IsLoopback()
}
