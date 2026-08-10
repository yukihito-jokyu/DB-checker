package domain

import (
	"errors"
	"net"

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
