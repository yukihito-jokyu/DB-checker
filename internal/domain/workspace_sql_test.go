package domain

import (
	"errors"
	"testing"

	pg_query "github.com/pganalyze/pg_query_go/v6"
)

// ワークスペースSQL検証
func TestValidateWorkspaceSQL(t *testing.T) {
	tests := []struct {
		name      string
		dbType    DBType
		query     string
		namespace string
		wantKind  WorkspaceSQLKind
		wantErr   bool
	}{
		{
			name:      "PostgreSQLのCTE付きSELECTを許可する",
			dbType:    DBTypePostgres,
			query:     "WITH selected AS (SELECT 1) SELECT * FROM selected",
			namespace: "app_schema",
			wantKind:  WorkspaceSQLSelect,
		},
		{
			name:      "MySQLのINSERTを許可する",
			dbType:    DBTypeMySQL,
			query:     "INSERT INTO users (id) VALUES (1)",
			namespace: "db_checker",
			wantKind:  WorkspaceSQLInsert,
		},
		{
			name:      "MySQLのUPDATEを許可する",
			dbType:    DBTypeMySQL,
			query:     "UPDATE users SET id = 1",
			namespace: "db_checker",
			wantKind:  WorkspaceSQLUpdate,
		},
		{
			name:      "MySQLの同一database修飾SELECTを許可する",
			dbType:    DBTypeMySQL,
			query:     "SELECT * FROM db_checker.users",
			namespace: "db_checker",
			wantKind:  WorkspaceSQLSelect,
		},
		{
			name:      "PostgreSQLの複文を拒否する",
			dbType:    DBTypePostgres,
			query:     "SELECT 1; DELETE FROM users",
			namespace: "app_schema",
			wantErr:   true,
		},
		{
			name:      "MySQLのDDLを拒否する",
			dbType:    DBTypeMySQL,
			query:     "CREATE TABLE users (id INT)",
			namespace: "db_checker",
			wantErr:   true,
		},
		{
			name:      "PostgreSQLの構文エラーを拒否する",
			dbType:    DBTypePostgres,
			query:     "SELECT FROM",
			namespace: "app_schema",
			wantErr:   true,
		},
		{
			name:      "MySQLの構文エラーを拒否する",
			dbType:    DBTypeMySQL,
			query:     "SELECT FROM",
			namespace: "db_checker",
			wantErr:   true,
		},
		{
			name:      "空SQLを拒否する",
			dbType:    DBTypeMySQL,
			namespace: "db_checker",
			wantErr:   true,
		},
		{
			name:      "PostgreSQLの別schema参照を拒否する",
			dbType:    DBTypePostgres,
			query:     "UPDATE public.users SET name = 'x'",
			namespace: "verification_case",
			wantErr:   true,
		},
		{
			name:      "PostgreSQLの更新CTEを拒否する",
			dbType:    DBTypePostgres,
			query:     "WITH changed AS (DELETE FROM users RETURNING *) SELECT * FROM changed",
			namespace: "app_schema",
			wantErr:   true,
		},
		{
			name:      "PostgreSQLのINSERT CTEを拒否する",
			dbType:    DBTypePostgres,
			query:     "WITH created AS (INSERT INTO users (id) VALUES (1) RETURNING *) SELECT * FROM created",
			namespace: "app_schema",
			wantErr:   true,
		},
		{
			name:      "PostgreSQLのUPDATE CTEを拒否する",
			dbType:    DBTypePostgres,
			query:     "WITH changed AS (UPDATE users SET id = 1 RETURNING *) SELECT * FROM changed",
			namespace: "app_schema",
			wantErr:   true,
		},
		{
			name:      "PostgreSQLのSELECT INTOを拒否する",
			dbType:    DBTypePostgres,
			query:     "SELECT * INTO copied_users FROM users",
			namespace: "app_schema",
			wantErr:   true,
		},
		{
			name:      "MySQLの別database参照を拒否する",
			dbType:    DBTypeMySQL,
			query:     "DELETE FROM normal_database.users",
			namespace: "verification_case",
			wantErr:   true,
		},
		{
			name:      "PostgreSQLの別schema関数を拒否する",
			dbType:    DBTypePostgres,
			query:     "SELECT public.mutate_normal_data()",
			namespace: "verification_case",
			wantErr:   true,
		},
		{
			name:      "MySQLの別database関数を拒否する",
			dbType:    DBTypeMySQL,
			query:     "SELECT normal_database.mutate_normal_data()",
			namespace: "verification_case",
			wantErr:   true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotKind, err := ValidateWorkspaceSQL(tt.dbType, tt.query, tt.namespace)
			if gotErr := err != nil; gotErr != tt.wantErr {
				t.Fatalf("ValidateWorkspaceSQL() error = %v, want error %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if gotKind != tt.wantKind {
				t.Errorf("ValidateWorkspaceSQL() kind = %q, want %q", gotKind, tt.wantKind)
			}
		})
	}
}

// PostgreSQLワークスペースSQL検証
func TestValidatePostgresWorkspaceSQL(t *testing.T) {
	tests := []struct {
		name     string
		query    string
		wantKind WorkspaceSQLKind
		wantErr  bool
	}{
		{
			name:    "nil文を拒否する",
			wantErr: true,
		},
		{
			name:     "INSERTを分類する",
			query:    "INSERT INTO users (id) VALUES (1)",
			wantKind: WorkspaceSQLInsert,
		},
		{
			name:     "UPDATEを分類する",
			query:    "UPDATE users SET id = 1",
			wantKind: WorkspaceSQLUpdate,
		},
		{
			name:     "DELETEを分類する",
			query:    "DELETE FROM users",
			wantKind: WorkspaceSQLDelete,
		},
		{
			name:    "未対応文を拒否する",
			query:   "CREATE TABLE users (id integer)",
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var statement *pg_query.Node
			if tt.query != "" {
				parsed, err := pg_query.Parse(tt.query)
				if err != nil {
					t.Fatalf("Parse() error = %v", err)
				}
				statement = parsed.GetStmts()[0].GetStmt()
			}

			gotKind, err := validatePostgresWorkspaceSQL(statement, "app_schema")
			if gotErr := err != nil; gotErr != tt.wantErr {
				t.Fatalf("validatePostgresWorkspaceSQL() error = %v, want error %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if gotKind != tt.wantKind {
				t.Errorf("validatePostgresWorkspaceSQL() = %q, want %q", gotKind, tt.wantKind)
			}
		})
	}
}

// ワークスペース実行計画SQL検証
func TestValidateWorkspaceExplainSQL(t *testing.T) {
	tests := []struct {
		name    string
		dbType  DBType
		query   string
		wantErr error
	}{
		{
			name:   "SELECTを許可する",
			dbType: DBTypeMySQL,
			query:  "SELECT * FROM users",
		},
		{
			name:    "更新SQLを拒否する",
			dbType:  DBTypeMySQL,
			query:   "UPDATE users SET name = 'updated'",
			wantErr: ErrWorkspaceSQLRejected,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateWorkspaceExplainSQL(tt.dbType, tt.query, "workspace")
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("ValidateWorkspaceExplainSQL() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

// 実行計画正規化
func TestNormalizeExecutionPlan(t *testing.T) {
	tests := []struct {
		name       string
		dbType     DBType
		rawPlan    string
		wantNode   string
		wantTable  string
		wantChild  string
		wantActual bool
		wantCost   bool
		wantErr    bool
	}{
		{
			name:       "PostgreSQL計画を正規化する",
			dbType:     DBTypePostgres,
			rawPlan:    `[{"Plan":{"Node Type":"Index Scan","Relation Name":"users","Index Name":"users_pkey","Plan Rows":10,"Total Cost":3.5,"Plans":[{"Node Type":"Seq Scan","Relation Name":"roles"}]}}]`,
			wantNode:   "Index Scan",
			wantTable:  "users",
			wantChild:  "roles",
			wantActual: false,
			wantCost:   true,
		},
		{
			name:      "MySQL計画を正規化する",
			dbType:    DBTypeMySQL,
			rawPlan:   `{"query_block":{"nested_loop":[{"table":{"table_name":"users","access_type":"ref","key":"users_email","rows_examined_per_scan":2,"cost_info":{"prefix_cost":"1.2"}}}]}}`,
			wantNode:  "ref",
			wantTable: "users",
			wantCost:  true,
		},
		{
			name:     "MySQLのテーブル非参照計画を正規化する",
			dbType:   DBTypeMySQL,
			rawPlan:  `{"query_block":{"message":"No tables used"}}`,
			wantNode: "message",
		},
		{
			name:    "不正な計画を拒否する",
			dbType:  DBTypePostgres,
			rawPlan: "invalid",
			wantErr: true,
		},
		{
			name:    "空の計画を拒否する",
			dbType:  DBTypeMySQL,
			wantErr: true,
		},
		{
			name:    "PostgreSQLの複数ルートを拒否する",
			dbType:  DBTypePostgres,
			rawPlan: `[{},{}]`,
			wantErr: true,
		},
		{
			name:    "PostgreSQLのルート欠落を拒否する",
			dbType:  DBTypePostgres,
			rawPlan: `[{}]`,
			wantErr: true,
		},
		{
			name:    "MySQLの未知形式を拒否する",
			dbType:  DBTypeMySQL,
			rawPlan: `{"unexpected":true}`,
			wantErr: true,
		},
		{
			name:    "MySQLの配列形式を拒否する",
			dbType:  DBTypeMySQL,
			rawPlan: `[]`,
			wantErr: true,
		},
		{
			name:    "MySQLの空ノードを拒否する",
			dbType:  DBTypeMySQL,
			rawPlan: `{"query_block":{"select_id":1}}`,
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan, err := NormalizeExecutionPlan(tt.dbType, tt.rawPlan)
			if gotErr := err != nil; gotErr != tt.wantErr {
				t.Fatalf("NormalizeExecutionPlan() error = %v, want error %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if got := plan.RawPlan; got != tt.rawPlan {
				t.Errorf("RawPlan = %q, want %q", got, tt.rawPlan)
			}
			if len(plan.Nodes) != 1 {
				t.Fatalf("Nodes length = %d, want 1", len(plan.Nodes))
			}
			node := plan.Nodes[0]
			if got := node.NodeType; got != tt.wantNode {
				t.Errorf("NodeType = %q, want %q", got, tt.wantNode)
			}
			if got := node.TableName; got != tt.wantTable {
				t.Errorf("TableName = %q, want %q", got, tt.wantTable)
			}
			if got := node.ActualRows != nil; got != tt.wantActual {
				t.Errorf("ActualRows found = %v, want %v", got, tt.wantActual)
			}
			if tt.wantCost && node.EstimatedCost == nil {
				t.Error("EstimatedCost = nil, want value")
			}
			if tt.wantChild == "" {
				return
			}
			if len(node.Children) != 1 {
				t.Fatalf("Children length = %d, want 1", len(node.Children))
			}
			if got := node.Children[0].TableName; got != tt.wantChild {
				t.Errorf("Children[0].TableName = %q, want %q", got, tt.wantChild)
			}
		})
	}
}

// MySQL実行計画子ノード順序
func TestNormalizeMySQLExecutionPlanNodeOrder(t *testing.T) {
	plan, err := NormalizeExecutionPlan(DBTypeMySQL, `{"query_block":{"nested_loop":[{"table":{"table_name":"first","access_type":"ALL"}},{"table":{"table_name":"second","access_type":"ref"}}],"ordering_operation":{"table":{"table_name":"third"}}}}`)
	if err != nil {
		t.Fatalf("NormalizeExecutionPlan() error = %v, want nil", err)
	}
	if got := len(plan.Nodes); got != 3 {
		t.Fatalf("Nodes length = %d, want 3", got)
	}
	for index, want := range []string{
		"first",
		"second",
		"third",
	} {
		if got := plan.Nodes[index].TableName; got != want {
			t.Errorf("Nodes[%d].TableName = %q, want %q", index, got, want)
		}
	}
	if got := plan.Nodes[2].NodeType; got != "table" {
		t.Errorf("Nodes[2].NodeType = %q, want %q", got, "table")
	}
}

// PostgreSQL関数namespace取得
func TestPostgresFunctionNamespace(t *testing.T) {
	stringNode := func(value string) *pg_query.Node {
		return &pg_query.Node{Node: &pg_query.Node_String_{String_: &pg_query.String{Sval: value}}}
	}
	tests := []struct {
		name     string
		function *pg_query.FuncCall
		want     string
	}{
		{
			name:     "修飾なし関数は空文字を返す",
			function: &pg_query.FuncCall{Funcname: []*pg_query.Node{stringNode("count")}},
		},
		{
			name: "schema修飾関数はschemaを返す",
			function: &pg_query.FuncCall{Funcname: []*pg_query.Node{
				stringNode("app_schema"),
				stringNode("run"),
			}},
			want: "app_schema",
		},
		{
			name: "三階層以上の関数を拒否値へ変換する",
			function: &pg_query.FuncCall{Funcname: []*pg_query.Node{
				stringNode("catalog"),
				stringNode("app_schema"),
				stringNode("run"),
			}},
			want: "\x00",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := postgresFunctionNamespace(tt.function); got != tt.want {
				t.Errorf("postgresFunctionNamespace() = %q, want %q", got, tt.want)
			}
		})
	}
}

// ローカルDB接続先判定
func TestIsLocalDatabaseHost(t *testing.T) {
	tests := []struct {
		name string
		host string
		want bool
	}{
		{
			name: "localhostを拒否する",
			host: "localhost",
			want: false,
		},
		{
			name: "IPv4ループバックを許可する",
			host: "127.0.0.1",
			want: true,
		},
		{
			name: "IPv6ループバックを許可する",
			host: "::1",
			want: true,
		},
		{
			name: "リモート接続先を拒否する",
			host: "192.0.2.1",
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsLocalDatabaseHost(tt.host); got != tt.want {
				t.Errorf("IsLocalDatabaseHost() = %v, want %v", got, tt.want)
			}
		})
	}
}
