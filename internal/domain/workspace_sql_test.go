package domain

import (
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
