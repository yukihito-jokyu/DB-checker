package repository

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yukihito-jokyu/DB-checker/internal/domain"
	apperr "github.com/yukihito-jokyu/DB-checker/internal/errors"
)

const verificationScenarioTestDriverName = "verification-scenario-test"

var (
	verificationScenarioTestScripts   = map[string]verificationScenarioDatabaseScript{}
	verificationScenarioTestScriptsMu sync.Mutex
)

type verificationScenarioDatabaseScript struct {
	query func(string) (driver.Rows, error)
	exec  func(string) (driver.Result, error)
	begin func() (driver.Tx, error)
}

type verificationScenarioTestDriver struct{}

type verificationScenarioTestConnection struct {
	script verificationScenarioDatabaseScript
}

type verificationScenarioTestTransaction struct {
	commitErr error
}

type verificationScenarioTestResult struct {
	rowsAffected    int64
	rowsAffectedErr error
}

type verificationScenarioTestRows struct {
	columns []string
	values  [][]driver.Value
	nextErr error
	index   int
}

// テスト用SQLiteドライバ登録
func init() {
	sql.Register(verificationScenarioTestDriverName, verificationScenarioTestDriver{})
}

// テスト用SQLite接続生成
func (verificationScenarioTestDriver) Open(name string) (driver.Conn, error) {
	verificationScenarioTestScriptsMu.Lock()
	script, exists := verificationScenarioTestScripts[name]
	verificationScenarioTestScriptsMu.Unlock()
	if !exists {
		return nil, fmt.Errorf("test database script not found: %s", name)
	}

	return verificationScenarioTestConnection{script: script}, nil
}

// テスト用接続終了
func (verificationScenarioTestConnection) Close() error { return nil }

// テスト用接続開始
func (verificationScenarioTestConnection) Begin() (driver.Tx, error) {
	return verificationScenarioTestTransaction{}, nil
}

// テスト用接続実行
func (c verificationScenarioTestConnection) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare is not supported")
}

// テスト用クエリ実行
func (c verificationScenarioTestConnection) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	if c.script.query == nil {
		return nil, fmt.Errorf("unexpected query: %s", query)
	}

	return c.script.query(query)
}

// テスト用SQL実行
func (c verificationScenarioTestConnection) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	if c.script.exec == nil {
		return driver.RowsAffected(1), nil
	}

	return c.script.exec(query)
}

// テスト用トランザクション開始
func (c verificationScenarioTestConnection) BeginTx(_ context.Context, _ driver.TxOptions) (driver.Tx, error) {
	if c.script.begin == nil {
		return verificationScenarioTestTransaction{}, nil
	}

	return c.script.begin()
}

// テスト用トランザクション確定
func (t verificationScenarioTestTransaction) Commit() error { return t.commitErr }

// テスト用トランザクション取消
func (verificationScenarioTestTransaction) Rollback() error { return nil }

// テスト用更新件数取得
func (r verificationScenarioTestResult) RowsAffected() (int64, error) {
	return r.rowsAffected, r.rowsAffectedErr
}

// テスト用最終ID取得
func (verificationScenarioTestResult) LastInsertId() (int64, error) {
	return 0, nil
}

// テスト用行列名取得
func (r *verificationScenarioTestRows) Columns() []string { return r.columns }

// テスト用行列終了
func (*verificationScenarioTestRows) Close() error { return nil }

// テスト用行走査
func (r *verificationScenarioTestRows) Next(dest []driver.Value) error {
	if r.index < len(r.values) {
		copy(dest, r.values[r.index])
		r.index++

		return nil
	}
	if r.nextErr != nil {
		return r.nextErr
	}

	return io.EOF
}

// SQLiteシナリオ作成検証
func TestSQLiteVerificationScenarioRepositoryCreateVerificationScenario(t *testing.T) {
	createdAt := mustParseScenarioTime(t, "2026-08-08T11:00:00.123456789Z")
	scenario, err := domain.NewVerificationScenario("scenario-1", "検証", "orders", []byte(`{"z":1,"a":{"id":{"kind":"sequence"}}}`), nil, createdAt, createdAt)
	if err != nil {
		t.Fatalf("NewVerificationScenario() error = %v", err)
	}
	tests := []struct {
		name      string
		profileID string
		wantFound bool
	}{
		{
			name:      "プロファイルに紐付けてJSONと時刻を保存する",
			profileID: "profile-1",
			wantFound: true,
		},
		{
			name:      "別プロファイルからは取得できない",
			profileID: "profile-2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := NewSQLiteVerificationScenarioRepository(t.TempDir())
			if err := repository.Initialize(context.Background()); err != nil {
				t.Fatalf("Initialize() error = %v", err)
			}
			if err := repository.CreateVerificationScenario(context.Background(), "profile-1", scenario); err != nil {
				t.Fatalf("CreateVerificationScenario() error = %v", err)
			}

			got, found, err := repository.GetVerificationScenario(context.Background(), tt.profileID, scenario.ID)
			if err != nil {
				t.Fatalf("GetVerificationScenario() error = %v", err)
			}
			if found != tt.wantFound {
				t.Fatalf("GetVerificationScenario() found = %v, want %v", found, tt.wantFound)
			}
			if !tt.wantFound {
				return
			}
			if !reflect.DeepEqual(got, scenario) {
				t.Errorf("GetVerificationScenario() = %#v, want %#v", got, scenario)
			}
		})
	}
}

// SQLiteシナリオ作成障害検証
func TestSQLiteVerificationScenarioRepositoryCreateVerificationScenarioFailures(t *testing.T) {
	scenario, err := domain.NewVerificationScenario("scenario-1", "検証", "orders", []byte(`{}`), nil, time.Now().UTC(), time.Now().UTC())
	if err != nil {
		t.Fatalf("NewVerificationScenario() error = %v", err)
	}
	cyclicDefinition := map[string]any{}
	cyclicDefinition["cycle"] = cyclicDefinition
	marshalFailureScenario := domain.VerificationScenario{
		ID:           "scenario-1",
		Name:         "検証",
		PrimaryTable: "orders",
		Definition:   cyclicDefinition,
		CreatedAt:    time.Now().UTC(),
		UpdatedAt:    time.Now().UTC(),
	}
	tests := []struct {
		name     string
		open     func(string, string) (*sql.DB, error)
		scenario domain.VerificationScenario
		want     string
	}{
		{
			name: "データベースオープン失敗",
			open: func(string, string) (*sql.DB, error) {
				return nil, errors.New("open failed")
			},
			scenario: scenario,
			want:     "open verification scenario database",
		},
		{
			name: "定義JSON符号化失敗",
			open: verificationScenarioScriptOpener("create-insert-error", verificationScenarioDatabaseScript{
				exec: func(string) (driver.Result, error) {
					return nil, errors.New("INSERT should not be called")
				},
			}),
			scenario: marshalFailureScenario,
			want:     "encode verification scenario definition",
		},
		{
			name: "INSERT失敗",
			open: verificationScenarioScriptOpener("create-insert-error", verificationScenarioDatabaseScript{
				exec: func(string) (driver.Result, error) {
					return nil, errors.New("insert failed")
				},
			}),
			scenario: scenario,
			want:     "insert verification scenario",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withVerificationScenarioOpener(t, tt.open)
			repository := NewSQLiteVerificationScenarioRepository(t.TempDir())

			err := repository.CreateVerificationScenario(context.Background(), "profile-1", tt.scenario)
			if !containsErrorText(err, tt.want) {
				t.Errorf("CreateVerificationScenario() error = %v, want text %q", err, tt.want)
			}
		})
	}
}

// SQLiteシナリオ更新検証
func TestSQLiteVerificationScenarioRepositoryUpdateVerificationScenario(t *testing.T) {
	workspaceName := "verification_orders"
	createdAt := mustParseScenarioTime(t, "2026-08-08T11:00:00Z")
	updatedAt := mustParseScenarioTime(t, "2026-08-08T12:00:00.123456789Z")
	updatedScenario, err := domain.NewVerificationScenario("scenario-1", "更新後", "users", []byte(`{"rowCounts":{"users":20}}`), &workspaceName, createdAt, updatedAt)
	if err != nil {
		t.Fatalf("NewVerificationScenario() error = %v", err)
	}
	tests := []struct {
		name      string
		profileID string
		seed      []verificationScenarioSeed
		wantFound bool
	}{
		{
			name:      "定義と更新日時だけを同一プロファイルで更新する",
			profileID: "profile-1",
			seed: []verificationScenarioSeed{
				{
					id:             "scenario-1",
					profileID:      "profile-1",
					name:           "更新前",
					primaryTable:   "orders",
					definitionJSON: `{"rowCounts":{"orders":10}}`,
					workspaceName:  &workspaceName,
					createdAt:      createdAt.Format(time.RFC3339Nano),
					updatedAt:      createdAt.Format(time.RFC3339Nano),
				},
			},
			wantFound: true,
		},
		{
			name:      "他プロファイルのシナリオを更新しない",
			profileID: "profile-1",
			seed: []verificationScenarioSeed{
				{
					id:             "scenario-1",
					profileID:      "profile-2",
					name:           "更新前",
					primaryTable:   "orders",
					definitionJSON: `{"rowCounts":{"orders":10}}`,
					createdAt:      createdAt.Format(time.RFC3339Nano),
					updatedAt:      createdAt.Format(time.RFC3339Nano),
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := NewSQLiteVerificationScenarioRepository(t.TempDir())
			if err := repository.Initialize(context.Background()); err != nil {
				t.Fatalf("Initialize() error = %v", err)
			}
			for _, seed := range tt.seed {
				seedVerificationScenario(t, repository.databasePath, seed)
			}

			found, err := repository.UpdateVerificationScenario(context.Background(), tt.profileID, updatedScenario)
			if err != nil {
				t.Fatalf("UpdateVerificationScenario() error = %v", err)
			}
			if found != tt.wantFound {
				t.Fatalf("UpdateVerificationScenario() found = %v, want %v", found, tt.wantFound)
			}
			if !tt.wantFound {
				return
			}

			got, found, err := repository.GetVerificationScenario(context.Background(), tt.profileID, updatedScenario.ID)
			if err != nil {
				t.Fatalf("GetVerificationScenario() error = %v", err)
			}
			if !found {
				t.Fatal("GetVerificationScenario() found = false, want true")
			}
			if !reflect.DeepEqual(got, updatedScenario) {
				t.Errorf("GetVerificationScenario() = %#v, want %#v", got, updatedScenario)
			}
		})
	}
}

// SQLiteシナリオ更新障害検証
func TestSQLiteVerificationScenarioRepositoryUpdateVerificationScenarioFailures(t *testing.T) {
	scenario, err := domain.NewVerificationScenario("scenario-1", "検証", "orders", []byte(`{}`), nil, time.Now().UTC(), time.Now().UTC())
	if err != nil {
		t.Fatalf("NewVerificationScenario() error = %v", err)
	}
	cyclicDefinition := map[string]any{}
	cyclicDefinition["cycle"] = cyclicDefinition
	marshalFailureScenario := scenario
	marshalFailureScenario.Definition = cyclicDefinition
	tests := []struct {
		name     string
		open     func(string, string) (*sql.DB, error)
		scenario domain.VerificationScenario
		want     string
	}{
		{
			name: "データベースオープン失敗",
			open: func(string, string) (*sql.DB, error) {
				return nil, errors.New("open failed")
			},
			scenario: scenario,
			want:     "open verification scenario database",
		},
		{
			name:     "定義JSON符号化失敗",
			open:     verificationScenarioScriptOpener("update-marshal-error", verificationScenarioDatabaseScript{}),
			scenario: marshalFailureScenario,
			want:     "encode verification scenario definition",
		},
		{
			name: "UPDATE失敗",
			open: verificationScenarioScriptOpener("update-exec-error", verificationScenarioDatabaseScript{
				exec: func(string) (driver.Result, error) {
					return nil, errors.New("update failed")
				},
			}),
			scenario: scenario,
			want:     "update verification scenario",
		},
		{
			name: "更新件数取得失敗",
			open: verificationScenarioScriptOpener("update-rows-affected-error", verificationScenarioDatabaseScript{
				exec: func(string) (driver.Result, error) {
					return verificationScenarioTestResult{rowsAffectedErr: errors.New("rows affected failed")}, nil
				},
			}),
			scenario: scenario,
			want:     "count updated verification scenarios",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withVerificationScenarioOpener(t, tt.open)
			repository := NewSQLiteVerificationScenarioRepository(t.TempDir())

			_, err := repository.UpdateVerificationScenario(context.Background(), "profile-1", tt.scenario)
			if !containsErrorText(err, tt.want) {
				t.Errorf("UpdateVerificationScenario() error = %v, want text %q", err, tt.want)
			}
		})
	}
}

// SQLiteシナリオ一覧取得検証
func TestSQLiteVerificationScenarioRepositoryListVerificationScenarios(t *testing.T) {
	tests := []struct {
		name    string
		seed    []verificationScenarioSeed
		want    []domain.VerificationScenarioSummary
		profile string
	}{
		{
			name: "プロファイルで絞り込み更新日時とIDで並べる",
			seed: []verificationScenarioSeed{
				{
					id:           "scenario-2",
					profileID:    "profile-1",
					name:         "新しい",
					primaryTable: "orders",
					updatedAt:    "2026-08-08T12:00:00.123456789Z",
				},
				{
					id:           "scenario-1",
					profileID:    "profile-1",
					name:         "同時刻",
					primaryTable: "users",
					updatedAt:    "2026-08-08T12:00:00.123456789Z",
				},
				{
					id:           "scenario-other",
					profileID:    "profile-2",
					name:         "別プロファイル",
					primaryTable: "payments",
					updatedAt:    "2026-08-09T12:00:00Z",
				},
			},
			profile: "profile-1",
			want: []domain.VerificationScenarioSummary{
				{
					ID:           "scenario-1",
					Name:         "同時刻",
					PrimaryTable: "users",
					UpdatedAt:    mustParseScenarioTime(t, "2026-08-08T12:00:00.123456789Z"),
				},
				{
					ID:           "scenario-2",
					Name:         "新しい",
					PrimaryTable: "orders",
					UpdatedAt:    mustParseScenarioTime(t, "2026-08-08T12:00:00.123456789Z"),
				},
			},
		},
		{
			name:    "空一覧を空スライスで返す",
			profile: "profile-1",
			want:    []domain.VerificationScenarioSummary{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := NewSQLiteVerificationScenarioRepository(t.TempDir())
			if err := repository.Initialize(context.Background()); err != nil {
				t.Fatalf("Initialize() error = %v", err)
			}
			for _, seed := range tt.seed {
				seedVerificationScenario(t, repository.databasePath, seed)
			}

			got, err := repository.ListVerificationScenarios(context.Background(), tt.profile)
			if err != nil {
				t.Fatalf("ListVerificationScenarios() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ListVerificationScenarios() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

// SQLiteシナリオ一覧障害検証
func TestSQLiteVerificationScenarioRepositoryListVerificationScenariosFailures(t *testing.T) {
	tests := []struct {
		name string
		open func(string, string) (*sql.DB, error)
		want string
	}{
		{
			name: "データベースオープン失敗",
			open: func(string, string) (*sql.DB, error) {
				return nil, errors.New("open failed")
			},
			want: "open verification scenario database",
		},
		{
			name: "一覧クエリ失敗",
			open: verificationScenarioScriptOpener("list-query-error", verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					return nil, errors.New("list query failed")
				},
			}),
			want: "query verification scenarios",
		},
		{
			name: "行走査失敗",
			open: verificationScenarioScriptOpener("scan-error", verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					return &verificationScenarioTestRows{
						columns: []string{
							"id",
							"name",
							"primary_table",
							"updated_at",
						},
						values: [][]driver.Value{
							{
								nil,
								"name",
								"table",
								"2026-08-08T12:00:00Z",
							},
						},
					}, nil
				},
			}),
			want: "scan verification scenario",
		},
		{
			name: "不正な更新日時",
			open: verificationScenarioScriptOpener("time-error", verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					return verificationScenarioRows("scenario-1", "name", "table", "invalid"), nil
				},
			}),
			want: "parse verification scenario updated time",
		},
		{
			name: "行反復失敗",
			open: verificationScenarioScriptOpener("rows-error", verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					rows := verificationScenarioRows("scenario-1", "name", "table", "2026-08-08T12:00:00Z")
					rows.nextErr = errors.New("rows failed")

					return rows, nil
				},
			}),
			want: "iterate verification scenarios",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withVerificationScenarioOpener(t, tt.open)
			repository := NewSQLiteVerificationScenarioRepository(t.TempDir())

			_, err := repository.ListVerificationScenarios(context.Background(), "profile-1")
			if err == nil {
				t.Fatal("ListVerificationScenarios() error = nil, want error")
			}
			if !containsErrorText(err, tt.want) {
				t.Errorf("ListVerificationScenarios() error = %v, want text %q", err, tt.want)
			}
		})
	}
}

// SQLite実行履歴一覧取得検証
func TestSQLiteVerificationScenarioRepositoryListVerificationRuns(t *testing.T) {
	tests := []struct {
		name       string
		profileID  string
		scenarioID string
		seed       []struct {
			id         string
			profileID  string
			scenarioID string
			state      string
		}
		want []domain.VerificationRunSummary
	}{
		{
			name:       "プロファイルとシナリオで絞り込み新しい順に返す",
			profileID:  "profile-1",
			scenarioID: "scenario-1",
			seed: []struct {
				id         string
				profileID  string
				scenarioID string
				state      string
			}{
				{
					id:         "run-1",
					profileID:  "profile-1",
					scenarioID: "scenario-1",
					state:      "canceled",
				},
				{
					id:         "run-other-scenario",
					profileID:  "profile-1",
					scenarioID: "scenario-2",
					state:      "succeeded",
				},
				{
					id:         "run-other-profile",
					profileID:  "profile-2",
					scenarioID: "scenario-1",
					state:      "failed",
				},
				{
					id:         "run-2",
					profileID:  "profile-1",
					scenarioID: "scenario-1",
					state:      "succeeded",
				},
			},
			want: []domain.VerificationRunSummary{
				{
					RunID: "run-2",
					State: "succeeded",
				},
				{
					RunID: "run-1",
					State: "canceled",
				},
			},
		},
		{
			name:       "空履歴を空スライスで返す",
			profileID:  "profile-1",
			scenarioID: "scenario-1",
			want:       []domain.VerificationRunSummary{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := NewSQLiteVerificationScenarioRepository(t.TempDir())
			if err := repository.Initialize(context.Background()); err != nil {
				t.Fatalf("Initialize() error = %v", err)
			}
			database, err := sql.Open("sqlite", repository.databasePath)
			if err != nil {
				t.Fatalf("sql.Open() error = %v", err)
			}
			for _, run := range tt.seed {
				if _, err := database.ExecContext(context.Background(), `INSERT INTO verification_runs (id, profile_id, scenario_id, state) VALUES (?, ?, ?, ?)`, run.id, run.profileID, run.scenarioID, run.state); err != nil {
					t.Fatalf("INSERT verification_runs error = %v", err)
				}
			}
			if err := database.Close(); err != nil {
				t.Fatalf("database.Close() error = %v", err)
			}

			got, err := repository.ListVerificationRuns(context.Background(), tt.profileID, tt.scenarioID)
			if err != nil {
				t.Fatalf("ListVerificationRuns() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ListVerificationRuns() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

// SQLite実行履歴一覧取得障害検証
func TestSQLiteVerificationScenarioRepositoryListVerificationRunsFailures(t *testing.T) {
	tests := []struct {
		name string
		open func(string, string) (*sql.DB, error)
		want string
	}{
		{
			name: "データベースオープン失敗",
			open: func(string, string) (*sql.DB, error) {
				return nil, errors.New("open failed")
			},
			want: "open verification scenario database",
		},
		{
			name: "一覧クエリ失敗",
			open: verificationScenarioScriptOpener("runs-query-error", verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					return nil, errors.New("runs query failed")
				},
			}),
			want: "query verification runs",
		},
		{
			name: "行走査失敗",
			open: verificationScenarioScriptOpener("runs-scan-error", verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					return &verificationScenarioTestRows{
						columns: []string{
							"id",
							"state",
						},
						values: [][]driver.Value{
							{
								nil,
								"succeeded",
							},
						},
					}, nil
				},
			}),
			want: "scan verification run",
		},
		{
			name: "行反復失敗",
			open: verificationScenarioScriptOpener("runs-rows-error", verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					rows := &verificationScenarioTestRows{
						columns: []string{
							"id",
							"state",
						},
						values: [][]driver.Value{
							{
								"run-1",
								"succeeded",
							},
						},
					}
					rows.nextErr = errors.New("rows failed")

					return rows, nil
				},
			}),
			want: "iterate verification runs",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withVerificationScenarioOpener(t, tt.open)
			repository := NewSQLiteVerificationScenarioRepository(t.TempDir())

			_, err := repository.ListVerificationRuns(context.Background(), "profile-1", "scenario-1")
			if err == nil {
				t.Fatal("ListVerificationRuns() error = nil, want error")
			}
			if !containsErrorText(err, tt.want) {
				t.Errorf("ListVerificationRuns() error = %v, want text %q", err, tt.want)
			}
		})
	}
}

// SQLiteシナリオ詳細取得検証
func TestSQLiteVerificationScenarioRepositoryGetVerificationScenario(t *testing.T) {
	updatedAt := "2026-08-08T12:00:00.123456789Z"
	workspaceName := "verification_orders"
	tests := []struct {
		name       string
		seed       []verificationScenarioSeed
		profileID  string
		scenarioID string
		wantFound  bool
		want       domain.VerificationScenario
	}{
		{
			name: "同一プロファイルの詳細を返す",
			seed: []verificationScenarioSeed{
				{
					id:             "scenario-1",
					profileID:      "profile-1",
					name:           "検証",
					primaryTable:   "orders",
					definitionJSON: `{"rowCounts":{"orders":10}}`,
					workspaceName:  &workspaceName,
					createdAt:      "2026-08-08T11:00:00Z",
					updatedAt:      updatedAt,
				},
			},
			profileID:  "profile-1",
			scenarioID: "scenario-1",
			wantFound:  true,
			want: domain.VerificationScenario{
				ID:           "scenario-1",
				Name:         "検証",
				PrimaryTable: "orders",
				Definition: map[string]any{
					"rowCounts": map[string]any{
						"orders": float64(10),
					},
				},
				WorkspaceName: &workspaceName,
				CreatedAt:     mustParseScenarioTime(t, "2026-08-08T11:00:00Z"),
				UpdatedAt:     mustParseScenarioTime(t, updatedAt),
			},
		},
		{
			name: "他プロファイルのシナリオを返さない",
			seed: []verificationScenarioSeed{
				{
					id:           "scenario-1",
					profileID:    "profile-2",
					name:         "検証",
					primaryTable: "orders",
					createdAt:    "2026-08-08T11:00:00Z",
					updatedAt:    updatedAt,
				},
			},
			profileID:  "profile-1",
			scenarioID: "scenario-1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := NewSQLiteVerificationScenarioRepository(t.TempDir())
			for _, seed := range tt.seed {
				seedVerificationScenario(t, repository.databasePath, seed)
			}

			got, found, err := repository.GetVerificationScenario(context.Background(), tt.profileID, tt.scenarioID)
			if err != nil {
				t.Fatalf("GetVerificationScenario() error = %v", err)
			}
			if found != tt.wantFound {
				t.Fatalf("GetVerificationScenario() found = %v, want %v", found, tt.wantFound)
			}
			if !tt.wantFound {
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("GetVerificationScenario() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

// SQLiteシナリオ詳細取得障害検証
func TestSQLiteVerificationScenarioRepositoryGetVerificationScenarioFailures(t *testing.T) {
	tests := []struct {
		name string
		open func(string, string) (*sql.DB, error)
		want string
	}{
		{
			name: "データベースオープン失敗",
			open: func(string, string) (*sql.DB, error) {
				return nil, errors.New("open failed")
			},
			want: "open verification scenario database",
		},
		{
			name: "詳細クエリ失敗",
			open: verificationScenarioScriptOpener("get-query-error", verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					return nil, errors.New("get query failed")
				},
			}),
			want: "query verification scenario",
		},
		{
			name: "不正な作成日時",
			open: verificationScenarioScriptOpener("get-created-time-error", verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					return verificationScenarioDetailRows("scenario-1", "name", "table", `{}`, nil, "invalid", "2026-08-08T12:00:00Z"), nil
				},
			}),
			want: "parse verification scenario created time",
		},
		{
			name: "不正な更新日時",
			open: verificationScenarioScriptOpener("get-updated-time-error", verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					return verificationScenarioDetailRows("scenario-1", "name", "table", `{}`, nil, "2026-08-08T11:00:00Z", "invalid"), nil
				},
			}),
			want: "parse verification scenario updated time",
		},
		{
			name: "不正な定義JSON",
			open: verificationScenarioScriptOpener("get-definition-error", verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					return verificationScenarioDetailRows("scenario-1", "name", "table", `{`, nil, "2026-08-08T11:00:00Z", "2026-08-08T12:00:00Z"), nil
				},
			}),
			want: "decode verification scenario",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withVerificationScenarioOpener(t, tt.open)
			repository := NewSQLiteVerificationScenarioRepository(t.TempDir())

			_, _, err := repository.GetVerificationScenario(context.Background(), "profile-1", "scenario-1")
			if err == nil {
				t.Fatal("GetVerificationScenario() error = nil, want error")
			}
			if !containsErrorText(err, tt.want) {
				t.Errorf("GetVerificationScenario() error = %v, want text %q", err, tt.want)
			}
		})
	}
}

// SQLiteシナリオ削除検証
func TestSQLiteVerificationScenarioRepositoryDeleteVerificationScenario(t *testing.T) {
	tests := []struct {
		name            string
		profileID       string
		workspaceState  *string
		runState        *string
		removeWorkspace bool
		wantFound       bool
		wantRemoved     bool
		wantBusy        bool
	}{
		{
			name:           "停止済みworkspaceを残してシナリオを削除する",
			profileID:      "profile-1",
			workspaceState: stringPointer("inactive"),
			wantFound:      true,
		},
		{
			name:           "使用中workspaceを拒否する",
			profileID:      "profile-1",
			workspaceState: stringPointer("active"),
			wantBusy:       true,
		},
		{
			name:      "実行中runを拒否する",
			profileID: "profile-1",
			runState:  stringPointer("running"),
			wantBusy:  true,
		},
		{
			name:      "他プロファイルのシナリオを削除しない",
			profileID: "profile-2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := NewSQLiteVerificationScenarioRepository(t.TempDir())
			if err := repository.Initialize(context.Background()); err != nil {
				t.Fatalf("Initialize() error = %v", err)
			}
			seedVerificationScenario(t, repository.databasePath, verificationScenarioSeed{
				id:             "scenario-1",
				profileID:      "profile-1",
				name:           "検証",
				primaryTable:   "orders",
				definitionJSON: `{}`,
				updatedAt:      "2026-08-08T12:00:00Z",
			})
			database, err := sql.Open("sqlite", repository.databasePath)
			if err != nil {
				t.Fatalf("sql.Open() error = %v", err)
			}
			defer database.Close()
			if tt.workspaceState != nil {
				if _, err := database.ExecContext(context.Background(), `INSERT INTO verification_workspaces (profile_id, scenario_id, state) VALUES (?, ?, ?)`, "profile-1", "scenario-1", *tt.workspaceState); err != nil {
					t.Fatalf("INSERT verification_workspaces error = %v", err)
				}
			}
			if tt.runState != nil {
				if _, err := database.ExecContext(context.Background(), `INSERT INTO verification_runs (id, profile_id, scenario_id, state) VALUES (?, ?, ?, ?)`, "run-1", "profile-1", "scenario-1", *tt.runState); err != nil {
					t.Fatalf("INSERT verification_runs error = %v", err)
				}
			}

			found, workspaceRemoved, busy, err := repository.DeleteVerificationScenario(context.Background(), tt.profileID, "scenario-1", tt.removeWorkspace)
			if err != nil {
				t.Fatalf("DeleteVerificationScenario() error = %v", err)
			}
			if found != tt.wantFound {
				t.Errorf("DeleteVerificationScenario() found = %v, want %v", found, tt.wantFound)
			}
			if workspaceRemoved != tt.wantRemoved {
				t.Errorf("DeleteVerificationScenario() workspace removed = %v, want %v", workspaceRemoved, tt.wantRemoved)
			}
			if busy != tt.wantBusy {
				t.Errorf("DeleteVerificationScenario() busy = %v, want %v", busy, tt.wantBusy)
			}
		})
	}
}

// SQLiteシナリオ削除失敗検証
func TestSQLiteVerificationScenarioRepositoryDeleteVerificationScenarioFailures(t *testing.T) {
	tests := []struct {
		name string
		open func(string, string) (*sql.DB, error)
		want string
	}{
		{
			name: "データベースオープン失敗を返す",
			open: func(string, string) (*sql.DB, error) {
				return nil, errors.New("open failed")
			},
			want: "open verification scenario database",
		},
		{
			name: "トランザクション開始失敗を返す",
			open: verificationScenarioScriptOpener("delete-begin-error", verificationScenarioDatabaseScript{
				begin: func() (driver.Tx, error) {
					return nil, errors.New("begin failed")
				},
			}),
			want: "begin verification scenario deletion",
		},
		{
			name: "workspace状態確認失敗を返す",
			open: verificationScenarioScriptOpener("delete-workspace-query-error", verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					return nil, errors.New("workspace query failed")
				},
			}),
			want: "check verification workspace state",
		},
		{
			name: "run状態確認失敗を返す",
			open: verificationScenarioScriptOpener("delete-run-query-error", verificationScenarioDatabaseScript{
				query: func(query string) (driver.Rows, error) {
					if containsErrorTextValue(query, "verification_workspaces") {
						return verificationScenarioExistsRows(false), nil
					}

					return nil, errors.New("run query failed")
				},
			}),
			want: "check verification run state",
		},
		{
			name: "専用検証先の物理削除未対応を返す",
			open: verificationScenarioScriptOpener("delete-workspace-removal-unsupported", verificationScenarioDatabaseScript{
				query: verificationScenarioInactiveRows,
			}),
			want: "verification workspace removal must be coordinated by usecase",
		},
		{
			name: "シナリオ削除失敗を返す",
			open: verificationScenarioScriptOpener("delete-scenario-error", verificationScenarioDatabaseScript{
				query: verificationScenarioInactiveRows,
				exec: func(string) (driver.Result, error) {
					return nil, errors.New("delete failed")
				},
			}),
			want: "delete verification scenario",
		},
		{
			name: "削除件数取得失敗を返す",
			open: verificationScenarioScriptOpener("delete-rows-affected-error", verificationScenarioDatabaseScript{
				query: verificationScenarioInactiveRows,
				exec: func(string) (driver.Result, error) {
					return verificationScenarioTestResult{rowsAffectedErr: errors.New("count failed")}, nil
				},
			}),
			want: "count deleted verification scenarios",
		},
		{
			name: "コミット失敗を返す",
			open: verificationScenarioScriptOpener("delete-commit-error", verificationScenarioDatabaseScript{
				query: verificationScenarioInactiveRows,
				begin: func() (driver.Tx, error) {
					return verificationScenarioTestTransaction{commitErr: errors.New("commit failed")}, nil
				},
			}),
			want: "commit verification scenario deletion",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withVerificationScenarioOpener(t, tt.open)
			repository := NewSQLiteVerificationScenarioRepository(t.TempDir())

			_, _, _, err := repository.DeleteVerificationScenario(context.Background(), "profile-1", "scenario-1", tt.name == "専用検証先の物理削除未対応を返す")
			if !containsErrorText(err, tt.want) {
				t.Errorf("DeleteVerificationScenario() error = %v, want text %q", err, tt.want)
			}
		})
	}
}

// SQLite専用検証先削除未対応時の状態保持検証
func TestSQLiteVerificationScenarioRepositoryDeleteVerificationScenarioKeepsStateWhenWorkspaceRemovalIsUnsupported(t *testing.T) {
	repository := NewSQLiteVerificationScenarioRepository(t.TempDir())
	if err := repository.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	seedVerificationScenario(t, repository.databasePath, verificationScenarioSeed{
		id:             "scenario-1",
		profileID:      "profile-1",
		name:           "検証",
		primaryTable:   "orders",
		definitionJSON: `{}`,
		updatedAt:      "2026-08-08T12:00:00Z",
	})
	database, err := sql.Open("sqlite", repository.databasePath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer database.Close()
	if _, err := database.ExecContext(context.Background(), `INSERT INTO verification_workspaces (profile_id, scenario_id, state) VALUES (?, ?, ?)`, "profile-1", "scenario-1", "inactive"); err != nil {
		t.Fatalf("INSERT verification_workspaces error = %v", err)
	}

	_, _, _, err = repository.DeleteVerificationScenario(context.Background(), "profile-1", "scenario-1", true)
	if !containsErrorText(err, "verification workspace removal must be coordinated by usecase") {
		t.Errorf("DeleteVerificationScenario() error = %v, want unsupported workspace removal error", err)
	}
	for _, query := range []string{
		`SELECT COUNT(*) FROM scenarios WHERE profile_id = 'profile-1' AND id = 'scenario-1'`,
		`SELECT COUNT(*) FROM verification_workspaces WHERE profile_id = 'profile-1' AND scenario_id = 'scenario-1'`,
	} {
		var count int
		if err := database.QueryRowContext(context.Background(), query).Scan(&count); err != nil {
			t.Fatalf("state count query error = %v", err)
		}
		if count != 1 {
			t.Errorf("state count = %d, want 1", count)
		}
	}
}

// SQLite検証状態永続化検証
func TestSQLiteVerificationScenarioRepositoryVerificationStatePersistence(t *testing.T) {
	tests := []struct {
		name             string
		workspaceState   string
		runState         string
		deleteWorkspace  bool
		updateProfileID  string
		wantFound        bool
		wantUpdated      bool
		wantScenarioBusy bool
		wantRunBusy      bool
	}{
		{
			name:             "ワークスペースを更新して使用中と判定する",
			workspaceState:   "creating",
			runState:         "running",
			updateProfileID:  "profile-1",
			wantFound:        true,
			wantUpdated:      true,
			wantScenarioBusy: true,
			wantRunBusy:      true,
		},
		{
			name:             "ワークスペースを削除して実行状態を更新しない",
			workspaceState:   "inactive",
			deleteWorkspace:  true,
			updateProfileID:  "profile-2",
			wantScenarioBusy: true,
			wantRunBusy:      true,
		},
		{
			name:             "停止済み状態を使用中と判定しない",
			workspaceState:   "inactive",
			runState:         "completed",
			updateProfileID:  "profile-1",
			wantFound:        true,
			wantUpdated:      true,
			wantScenarioBusy: false,
			wantRunBusy:      false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := newInitializedVerificationScenarioRepository(t)
			if err := repository.SaveVerificationWorkspace(context.Background(), "profile-1", "scenario-1", "verification_orders", "creating"); err != nil {
				t.Fatalf("SaveVerificationWorkspace() initial error = %v", err)
			}
			if err := repository.SaveVerificationWorkspace(context.Background(), "profile-1", "scenario-1", "verification_orders_v2", tt.workspaceState); err != nil {
				t.Fatalf("SaveVerificationWorkspace() error = %v", err)
			}
			if tt.deleteWorkspace {
				if err := repository.DeleteVerificationWorkspace(context.Background(), "profile-1", "scenario-1"); err != nil {
					t.Fatalf("DeleteVerificationWorkspace() error = %v", err)
				}
			}
			if err := repository.CreateVerificationRun(context.Background(), "profile-1", "scenario-1", "run-1"); err != nil {
				t.Fatalf("CreateVerificationRun() error = %v", err)
			}

			gotUpdated, err := repository.UpdateVerificationRunState(context.Background(), tt.updateProfileID, "run-1", tt.runState)
			if err != nil {
				t.Fatalf("UpdateVerificationRunState() error = %v", err)
			}
			if gotUpdated != tt.wantUpdated {
				t.Errorf("UpdateVerificationRunState() updated = %v, want %v", gotUpdated, tt.wantUpdated)
			}

			gotWorkspaceState, gotWorkspaceName, gotWorkspaceFound, err := repository.GetVerificationWorkspace(context.Background(), "profile-1", "scenario-1")
			if err != nil {
				t.Fatalf("GetVerificationWorkspace() error = %v", err)
			}
			if gotWorkspaceFound != !tt.deleteWorkspace {
				t.Errorf("GetVerificationWorkspace() found = %v, want %v", gotWorkspaceFound, !tt.deleteWorkspace)
			}
			if gotWorkspaceFound {
				if gotWorkspaceState != tt.workspaceState {
					t.Errorf("GetVerificationWorkspace() state = %q, want %q", gotWorkspaceState, tt.workspaceState)
				}
				if gotWorkspaceName != "verification_orders_v2" {
					t.Errorf("GetVerificationWorkspace() name = %q, want %q", gotWorkspaceName, "verification_orders_v2")
				}
			}

			gotScenarioID, gotRunState, gotRunFound, err := repository.GetVerificationRunState(context.Background(), tt.updateProfileID, "run-1")
			if err != nil {
				t.Fatalf("GetVerificationRun() error = %v", err)
			}
			if gotRunFound != tt.wantFound {
				t.Fatalf("GetVerificationRun() found = %v, want %v", gotRunFound, tt.wantFound)
			}
			if gotRunFound {
				if gotScenarioID != "scenario-1" {
					t.Errorf("GetVerificationRun() scenario ID = %q, want %q", gotScenarioID, "scenario-1")
				}
				wantRunState := "prepared"
				if tt.wantUpdated {
					wantRunState = tt.runState
				}
				if gotRunState != wantRunState {
					t.Errorf("GetVerificationRun() state = %q, want %q", gotRunState, wantRunState)
				}
			}

			gotScenarioBusy, err := repository.IsVerificationScenarioBusy(context.Background(), "profile-1", "scenario-1")
			if err != nil {
				t.Fatalf("IsVerificationScenarioBusy() error = %v", err)
			}
			if gotScenarioBusy != tt.wantScenarioBusy {
				t.Errorf("IsVerificationScenarioBusy() = %v, want %v", gotScenarioBusy, tt.wantScenarioBusy)
			}
			gotRunBusy, err := repository.IsVerificationRunBusy(context.Background(), "profile-1", "scenario-1")
			if err != nil {
				t.Fatalf("IsVerificationRunBusy() error = %v", err)
			}
			if gotRunBusy != tt.wantRunBusy {
				t.Errorf("IsVerificationRunBusy() = %v, want %v", gotRunBusy, tt.wantRunBusy)
			}
		})
	}
}

// SQLite検証状態使用中分類検証
func TestSQLiteVerificationScenarioRepositoryVerificationStateBusyClassification(t *testing.T) {
	tests := []struct {
		name             string
		workspaceState   string
		runState         string
		wantScenarioBusy bool
		wantRunBusy      bool
	}{
		{
			name:             "activeワークスペースのみをシナリオ使用中と判定する",
			workspaceState:   "active",
			wantScenarioBusy: true,
		},
		{
			name:             "testワークスペースのみをシナリオ使用中と判定する",
			workspaceState:   "test",
			wantScenarioBusy: true,
		},
		{
			name:             "deletingワークスペースのみをシナリオ使用中と判定する",
			workspaceState:   "deleting",
			wantScenarioBusy: true,
		},
		{
			name:             "prepared実行のみを使用中と判定する",
			runState:         "prepared",
			wantScenarioBusy: true,
			wantRunBusy:      true,
		},
		{
			name:             "canceling実行のみを使用中と判定する",
			runState:         "canceling",
			wantScenarioBusy: true,
			wantRunBusy:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := newInitializedVerificationScenarioRepository(t)
			if tt.workspaceState != "" {
				if err := repository.SaveVerificationWorkspace(context.Background(), "profile-1", "scenario-1", "verification_orders", tt.workspaceState); err != nil {
					t.Fatalf("SaveVerificationWorkspace() error = %v", err)
				}
			}
			if tt.runState != "" {
				if err := repository.CreateVerificationRun(context.Background(), "profile-1", "scenario-1", "run-1"); err != nil {
					t.Fatalf("CreateVerificationRun() error = %v", err)
				}
				if tt.runState != "prepared" {
					updated, err := repository.UpdateVerificationRunState(context.Background(), "profile-1", "run-1", tt.runState)
					if err != nil {
						t.Fatalf("UpdateVerificationRunState() error = %v", err)
					}
					if !updated {
						t.Fatal("UpdateVerificationRunState() updated = false, want true")
					}
				}
			}

			gotScenarioBusy, err := repository.IsVerificationScenarioBusy(context.Background(), "profile-1", "scenario-1")
			if err != nil {
				t.Fatalf("IsVerificationScenarioBusy() error = %v", err)
			}
			if gotScenarioBusy != tt.wantScenarioBusy {
				t.Errorf("IsVerificationScenarioBusy() = %v, want %v", gotScenarioBusy, tt.wantScenarioBusy)
			}
			gotRunBusy, err := repository.IsVerificationRunBusy(context.Background(), "profile-1", "scenario-1")
			if err != nil {
				t.Fatalf("IsVerificationRunBusy() error = %v", err)
			}
			if gotRunBusy != tt.wantRunBusy {
				t.Errorf("IsVerificationRunBusy() = %v, want %v", gotRunBusy, tt.wantRunBusy)
			}
		})
	}
}

// SQLite検証状態プロファイル分離検証
func TestSQLiteVerificationScenarioRepositoryVerificationStateProfileIsolation(t *testing.T) {
	tests := []struct {
		name                       string
		profileID                  string
		otherProfileID             string
		scenarioID                 string
		runID                      string
		otherRunID                 string
		profileWorkspaceName       string
		profileWorkspaceState      string
		otherWorkspaceName         string
		otherWorkspaceState        string
		updatedRunState            string
		wantProfileWorkspaceFound  bool
		wantOtherWorkspaceFound    bool
		wantDeletedWorkspaceFound  bool
		wantProfileRunFound        bool
		wantOtherProfileRunFound   bool
		wantProfileScenarioID      string
		wantProfileRunState        string
		wantOtherProfileScenarioID string
		wantOtherProfileRunState   string
		wantProfileScenarioBusy    bool
		wantProfileRunBusy         bool
	}{
		{
			name:                       "同一シナリオIDの別プロファイル状態から分離する",
			profileID:                  "profile-1",
			otherProfileID:             "profile-2",
			scenarioID:                 "scenario-1",
			runID:                      "run-1",
			otherRunID:                 "run-2",
			profileWorkspaceName:       "verification_profile_1",
			profileWorkspaceState:      "inactive",
			otherWorkspaceName:         "verification_profile_2",
			otherWorkspaceState:        "active",
			updatedRunState:            "completed",
			wantProfileWorkspaceFound:  true,
			wantOtherWorkspaceFound:    true,
			wantDeletedWorkspaceFound:  false,
			wantProfileRunFound:        true,
			wantOtherProfileRunFound:   false,
			wantProfileScenarioID:      "scenario-1",
			wantProfileRunState:        "completed",
			wantOtherProfileScenarioID: "",
			wantOtherProfileRunState:   "",
			wantProfileScenarioBusy:    false,
			wantProfileRunBusy:         false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := newInitializedVerificationScenarioRepository(t)
			if err := repository.SaveVerificationWorkspace(context.Background(), tt.profileID, tt.scenarioID, tt.profileWorkspaceName, tt.profileWorkspaceState); err != nil {
				t.Fatalf("SaveVerificationWorkspace() profile-1 error = %v", err)
			}
			if err := repository.SaveVerificationWorkspace(context.Background(), tt.otherProfileID, tt.scenarioID, tt.otherWorkspaceName, tt.otherWorkspaceState); err != nil {
				t.Fatalf("SaveVerificationWorkspace() profile-2 error = %v", err)
			}
			if err := repository.CreateVerificationRun(context.Background(), tt.profileID, tt.scenarioID, tt.runID); err != nil {
				t.Fatalf("CreateVerificationRun() profile-1 error = %v", err)
			}
			updated, err := repository.UpdateVerificationRunState(context.Background(), tt.profileID, tt.runID, tt.updatedRunState)
			if err != nil {
				t.Fatalf("UpdateVerificationRunState() profile-1 error = %v", err)
			}
			if !updated {
				t.Fatal("UpdateVerificationRunState() updated = false, want true")
			}
			if err := repository.CreateVerificationRun(context.Background(), tt.otherProfileID, tt.scenarioID, tt.otherRunID); err != nil {
				t.Fatalf("CreateVerificationRun() profile-2 error = %v", err)
			}

			gotWorkspaceState, gotWorkspaceName, gotWorkspaceFound, err := repository.GetVerificationWorkspace(context.Background(), tt.profileID, tt.scenarioID)
			if err != nil {
				t.Fatalf("GetVerificationWorkspace() profile-1 error = %v", err)
			}
			if gotWorkspaceFound != tt.wantProfileWorkspaceFound {
				t.Fatalf("GetVerificationWorkspace() profile-1 found = %v, want %v", gotWorkspaceFound, tt.wantProfileWorkspaceFound)
			}
			if gotWorkspaceState != tt.profileWorkspaceState {
				t.Errorf("GetVerificationWorkspace() profile-1 state = %q, want %q", gotWorkspaceState, tt.profileWorkspaceState)
			}
			if gotWorkspaceName != tt.profileWorkspaceName {
				t.Errorf("GetVerificationWorkspace() profile-1 name = %q, want %q", gotWorkspaceName, tt.profileWorkspaceName)
			}
			if err := repository.DeleteVerificationWorkspace(context.Background(), tt.profileID, tt.scenarioID); err != nil {
				t.Fatalf("DeleteVerificationWorkspace() profile-1 error = %v", err)
			}

			_, _, gotProfile1WorkspaceFound, err := repository.GetVerificationWorkspace(context.Background(), tt.profileID, tt.scenarioID)
			if err != nil {
				t.Fatalf("GetVerificationWorkspace() deleted profile-1 error = %v", err)
			}
			if gotProfile1WorkspaceFound != tt.wantDeletedWorkspaceFound {
				t.Errorf("GetVerificationWorkspace() deleted profile-1 found = %v, want %v", gotProfile1WorkspaceFound, tt.wantDeletedWorkspaceFound)
			}
			gotProfile2WorkspaceState, gotProfile2WorkspaceName, gotProfile2WorkspaceFound, err := repository.GetVerificationWorkspace(context.Background(), tt.otherProfileID, tt.scenarioID)
			if err != nil {
				t.Fatalf("GetVerificationWorkspace() profile-2 error = %v", err)
			}
			if gotProfile2WorkspaceFound != tt.wantOtherWorkspaceFound {
				t.Fatalf("GetVerificationWorkspace() profile-2 found = %v, want %v", gotProfile2WorkspaceFound, tt.wantOtherWorkspaceFound)
			}
			if gotProfile2WorkspaceState != tt.otherWorkspaceState {
				t.Errorf("GetVerificationWorkspace() profile-2 state = %q, want %q", gotProfile2WorkspaceState, tt.otherWorkspaceState)
			}
			if gotProfile2WorkspaceName != tt.otherWorkspaceName {
				t.Errorf("GetVerificationWorkspace() profile-2 name = %q, want %q", gotProfile2WorkspaceName, tt.otherWorkspaceName)
			}

			gotScenarioID, gotRunState, gotRunFound, err := repository.GetVerificationRunState(context.Background(), tt.profileID, tt.runID)
			if err != nil {
				t.Fatalf("GetVerificationRun() profile-1 error = %v", err)
			}
			if gotRunFound != tt.wantProfileRunFound {
				t.Fatalf("GetVerificationRun() profile-1 found = %v, want %v", gotRunFound, tt.wantProfileRunFound)
			}
			if gotScenarioID != tt.wantProfileScenarioID {
				t.Errorf("GetVerificationRun() profile-1 scenario ID = %q, want %q", gotScenarioID, tt.wantProfileScenarioID)
			}
			if gotRunState != tt.wantProfileRunState {
				t.Errorf("GetVerificationRun() profile-1 state = %q, want %q", gotRunState, tt.wantProfileRunState)
			}

			gotOtherScenarioID, gotOtherRunState, gotOtherRunFound, err := repository.GetVerificationRunState(context.Background(), tt.otherProfileID, tt.runID)
			if err != nil {
				t.Fatalf("GetVerificationRun() other profile error = %v", err)
			}
			if gotOtherRunFound != tt.wantOtherProfileRunFound {
				t.Fatalf("GetVerificationRun() other profile found = %v, want %v", gotOtherRunFound, tt.wantOtherProfileRunFound)
			}
			if gotOtherScenarioID != tt.wantOtherProfileScenarioID {
				t.Errorf("GetVerificationRun() other profile scenario ID = %q, want %q", gotOtherScenarioID, tt.wantOtherProfileScenarioID)
			}
			if gotOtherRunState != tt.wantOtherProfileRunState {
				t.Errorf("GetVerificationRun() other profile state = %q, want %q", gotOtherRunState, tt.wantOtherProfileRunState)
			}

			gotScenarioBusy, err := repository.IsVerificationScenarioBusy(context.Background(), tt.profileID, tt.scenarioID)
			if err != nil {
				t.Fatalf("IsVerificationScenarioBusy() profile-1 error = %v", err)
			}
			if gotScenarioBusy != tt.wantProfileScenarioBusy {
				t.Errorf("IsVerificationScenarioBusy() profile-1 = %v, want %v", gotScenarioBusy, tt.wantProfileScenarioBusy)
			}
			gotRunBusy, err := repository.IsVerificationRunBusy(context.Background(), tt.profileID, tt.scenarioID)
			if err != nil {
				t.Fatalf("IsVerificationRunBusy() profile-1 error = %v", err)
			}
			if gotRunBusy != tt.wantProfileRunBusy {
				t.Errorf("IsVerificationRunBusy() profile-1 = %v, want %v", gotRunBusy, tt.wantProfileRunBusy)
			}
		})
	}
}

// SQLite検証状態永続化オープン障害検証
func TestSQLiteVerificationScenarioRepositoryVerificationStateOpenFailures(t *testing.T) {
	tests := []struct {
		name string
		call func(*SQLiteVerificationScenarioRepository) error
	}{
		{
			name: "ワークスペース取得",
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, _, _, err := repository.GetVerificationWorkspace(context.Background(), "profile-1", "scenario-1")

				return err
			},
		},
		{
			name: "ワークスペース保存",
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				return repository.SaveVerificationWorkspace(context.Background(), "profile-1", "scenario-1", "verification_orders", "active")
			},
		},
		{
			name: "ワークスペース削除",
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				return repository.DeleteVerificationWorkspace(context.Background(), "profile-1", "scenario-1")
			},
		},
		{
			name: "現在ワークスペース取得",
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, _, err := repository.GetCurrentVerificationWorkspace(context.Background(), "profile-1")

				return err
			},
		},
		{
			name: "現在ワークスペース保存",
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				return repository.SaveCurrentVerificationWorkspace(context.Background(), "profile-1", "scenario-1")
			},
		},
		{
			name: "現在ワークスペース削除",
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				return repository.DeleteCurrentVerificationWorkspace(context.Background(), "profile-1", "scenario-1")
			},
		},
		{
			name: "実行状態作成",
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				return repository.CreateVerificationRun(context.Background(), "profile-1", "scenario-1", "run-1")
			},
		},
		{
			name: "実行状態取得",
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, _, _, err := repository.GetVerificationRunState(context.Background(), "profile-1", "run-1")

				return err
			},
		},
		{
			name: "実行中状態取得",
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, _, _, err := repository.GetActiveVerificationRun(context.Background(), "profile-1", "scenario-1")

				return err
			},
		},
		{
			name: "実行状態更新",
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, err := repository.UpdateVerificationRunState(context.Background(), "profile-1", "run-1", "running")

				return err
			},
		},
		{
			name: "シナリオ使用中判定",
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, err := repository.IsVerificationScenarioBusy(context.Background(), "profile-1", "scenario-1")

				return err
			},
		},
		{
			name: "実行使用中判定",
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, err := repository.IsVerificationRunBusy(context.Background(), "profile-1", "scenario-1")

				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withVerificationScenarioOpener(t, func(string, string) (*sql.DB, error) {
				return nil, errors.New("open failed")
			})

			err := tt.call(NewSQLiteVerificationScenarioRepository(t.TempDir()))
			if !containsErrorText(err, "open verification scenario database") {
				t.Errorf("operation error = %v, want text %q", err, "open verification scenario database")
			}
		})
	}
}

// SQLite検証状態永続化SQL障害検証
func TestSQLiteVerificationScenarioRepositoryVerificationStateSQLFailures(t *testing.T) {
	tests := []struct {
		name   string
		script verificationScenarioDatabaseScript
		call   func(*SQLiteVerificationScenarioRepository) error
		want   string
	}{
		{
			name: "ワークスペース取得のクエリ失敗",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioQueryFailure,
			},
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, _, _, err := repository.GetVerificationWorkspace(context.Background(), "profile-1", "scenario-1")

				return err
			},
			want: "query verification workspace",
		},
		{
			name: "ワークスペース保存の実行失敗",
			script: verificationScenarioDatabaseScript{
				exec: verificationScenarioExecFailure,
			},
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				return repository.SaveVerificationWorkspace(context.Background(), "profile-1", "scenario-1", "verification_orders", "active")
			},
			want: "save verification workspace",
		},
		{
			name: "ワークスペース削除の実行失敗",
			script: verificationScenarioDatabaseScript{
				exec: verificationScenarioExecFailure,
			},
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				return repository.DeleteVerificationWorkspace(context.Background(), "profile-1", "scenario-1")
			},
			want: "delete verification workspace",
		},
		{
			name: "現在ワークスペース取得のクエリ失敗",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioQueryFailure,
			},
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, _, err := repository.GetCurrentVerificationWorkspace(context.Background(), "profile-1")

				return err
			},
			want: "query current verification workspace",
		},
		{
			name: "現在ワークスペース保存の実行失敗",
			script: verificationScenarioDatabaseScript{
				exec: verificationScenarioExecFailure,
			},
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				return repository.SaveCurrentVerificationWorkspace(context.Background(), "profile-1", "scenario-1")
			},
			want: "save current verification workspace",
		},
		{
			name: "現在ワークスペース削除の実行失敗",
			script: verificationScenarioDatabaseScript{
				exec: verificationScenarioExecFailure,
			},
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				return repository.DeleteCurrentVerificationWorkspace(context.Background(), "profile-1", "scenario-1")
			},
			want: "delete current verification workspace",
		},
		{
			name: "実行状態作成の実行失敗",
			script: verificationScenarioDatabaseScript{
				exec: verificationScenarioExecFailure,
			},
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				return repository.CreateVerificationRun(context.Background(), "profile-1", "scenario-1", "run-1")
			},
			want: "insert verification run",
		},
		{
			name: "実行状態取得のクエリ失敗",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioQueryFailure,
			},
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, _, _, err := repository.GetVerificationRunState(context.Background(), "profile-1", "run-1")

				return err
			},
			want: "query verification run",
		},
		{
			name: "実行中状態取得のクエリ失敗",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioQueryFailure,
			},
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, _, _, err := repository.GetActiveVerificationRun(context.Background(), "profile-1", "scenario-1")

				return err
			},
			want: "query active verification run",
		},
		{
			name: "実行状態更新の実行失敗",
			script: verificationScenarioDatabaseScript{
				exec: verificationScenarioExecFailure,
			},
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, err := repository.UpdateVerificationRunState(context.Background(), "profile-1", "run-1", "running")

				return err
			},
			want: "update verification run",
		},
		{
			name: "実行状態更新の更新件数取得失敗",
			script: verificationScenarioDatabaseScript{
				exec: func(string) (driver.Result, error) {
					return verificationScenarioTestResult{rowsAffectedErr: errors.New("rows affected failed")}, nil
				},
			},
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, err := repository.UpdateVerificationRunState(context.Background(), "profile-1", "run-1", "running")

				return err
			},
			want: "count updated verification runs",
		},
		{
			name: "実行中断状態更新の実行失敗",
			script: verificationScenarioDatabaseScript{
				exec: verificationScenarioExecFailure,
			},
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, err := repository.CancelVerificationRun(context.Background(), "profile-1", "run-1")

				return err
			},
			want: "cancel verification run",
		},
		{
			name: "実行中断状態更新の更新件数取得失敗",
			script: verificationScenarioDatabaseScript{
				exec: func(string) (driver.Result, error) {
					return verificationScenarioTestResult{rowsAffectedErr: errors.New("rows affected failed")}, nil
				},
			},
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, err := repository.CancelVerificationRun(context.Background(), "profile-1", "run-1")

				return err
			},
			want: "count canceled verification runs",
		},
		{
			name: "シナリオ使用中判定のクエリ失敗",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioQueryFailure,
			},
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, err := repository.IsVerificationScenarioBusy(context.Background(), "profile-1", "scenario-1")

				return err
			},
			want: "check verification scenario busy state",
		},
		{
			name: "実行使用中判定のクエリ失敗",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioQueryFailure,
			},
			call: func(repository *SQLiteVerificationScenarioRepository) error {
				_, err := repository.IsVerificationRunBusy(context.Background(), "profile-1", "scenario-1")

				return err
			},
			want: "check verification run state",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withVerificationScenarioOpener(t, verificationScenarioScriptOpener("verification-state-"+tt.name, tt.script))

			err := tt.call(NewSQLiteVerificationScenarioRepository(t.TempDir()))
			if !containsErrorText(err, tt.want) {
				t.Errorf("operation error = %v, want text %q", err, tt.want)
			}
		})
	}
}

// SQLiteシナリオDBバージョン1移行検証
func TestSQLiteVerificationScenarioRepositoryInitializeMigratesVersion1Database(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), verificationScenarioDatabaseName)
	database, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer database.Close()

	if _, err := database.ExecContext(context.Background(), `CREATE TABLE scenarios (
		id TEXT PRIMARY KEY,
		profile_id TEXT NOT NULL,
		name TEXT NOT NULL,
		primary_table TEXT NOT NULL,
		definition_json TEXT NOT NULL,
		workspace_name TEXT,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`); err != nil {
		t.Fatalf("CREATE TABLE scenarios error = %v", err)
	}
	if _, err := database.ExecContext(context.Background(), `INSERT INTO scenarios (id, profile_id, name, primary_table, definition_json, workspace_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, "scenario-1", "profile-1", "既存シナリオ", "orders", `{}`, "verification_orders", "2026-08-08T12:00:00Z", "2026-08-08T12:00:00Z"); err != nil {
		t.Fatalf("INSERT scenarios error = %v", err)
	}
	if _, err := database.ExecContext(context.Background(), "PRAGMA user_version = 1"); err != nil {
		t.Fatalf("PRAGMA user_version error = %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("database.Close() error = %v", err)
	}

	repository := NewSQLiteVerificationScenarioRepository(filepath.Dir(databasePath))
	if err := repository.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}

	database, err = sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer database.Close()
	var version int
	if err := database.QueryRowContext(context.Background(), "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("PRAGMA user_version query error = %v", err)
	}
	if version != 6 {
		t.Errorf("user_version = %d, want 6", version)
	}
	for _, table := range []string{
		"verification_workspaces",
		"verification_runs",
		"current_verification_workspaces",
	} {
		var found bool
		if err := database.QueryRowContext(context.Background(), `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?)`, table).Scan(&found); err != nil {
			t.Fatalf("table existence query error = %v", err)
		}
		if !found {
			t.Errorf("table %q = absent, want present", table)
		}
	}
	var name string
	if err := database.QueryRowContext(context.Background(), `SELECT name FROM scenarios WHERE profile_id = ? AND id = ?`, "profile-1", "scenario-1").Scan(&name); err != nil {
		t.Fatalf("existing scenario query error = %v", err)
	}
	if name != "既存シナリオ" {
		t.Errorf("scenario name = %q, want %q", name, "既存シナリオ")
	}
}

// SQLiteシナリオDBバージョン4の重複実行中Run移行検証
func TestSQLiteVerificationScenarioRepositoryInitializeMigratesVersion4DatabaseWithDuplicateActiveRuns(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), verificationScenarioDatabaseName)
	database, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer database.Close()

	for _, statement := range []string{
		`CREATE TABLE verification_workspaces (
			profile_id TEXT NOT NULL,
			scenario_id TEXT NOT NULL,
			workspace_name TEXT NOT NULL DEFAULT '',
			state TEXT NOT NULL,
			PRIMARY KEY (profile_id, scenario_id)
		)`,
		`CREATE TABLE verification_runs (
			id TEXT PRIMARY KEY,
			profile_id TEXT NOT NULL,
			scenario_id TEXT NOT NULL,
			state TEXT NOT NULL
		)`,
		`CREATE TABLE current_verification_workspaces (
			profile_id TEXT PRIMARY KEY,
			scenario_id TEXT NOT NULL
		)`,
	} {
		if _, err := database.ExecContext(context.Background(), statement); err != nil {
			t.Fatalf("CREATE TABLE error = %v", err)
		}
	}
	if _, err := database.ExecContext(context.Background(), `INSERT INTO verification_workspaces (profile_id, scenario_id, workspace_name, state) VALUES (?, ?, ?, ?)`, "profile-1", "scenario-1", "verification_orders", "test"); err != nil {
		t.Fatalf("INSERT verification_workspaces error = %v", err)
	}
	for _, run := range []struct {
		id    string
		state string
	}{
		{
			id:    "run-1",
			state: "prepared",
		},
		{
			id:    "run-2",
			state: "running",
		},
		{
			id:    "run-3",
			state: "canceling",
		},
	} {
		if _, err := database.ExecContext(context.Background(), `INSERT INTO verification_runs (id, profile_id, scenario_id, state) VALUES (?, ?, ?, ?)`, run.id, "profile-1", "scenario-1", run.state); err != nil {
			t.Fatalf("INSERT verification_runs error = %v", err)
		}
	}
	if _, err := database.ExecContext(context.Background(), `INSERT INTO current_verification_workspaces (profile_id, scenario_id) VALUES (?, ?)`, "profile-1", "scenario-1"); err != nil {
		t.Fatalf("INSERT current_verification_workspaces error = %v", err)
	}
	if _, err := database.ExecContext(context.Background(), "PRAGMA user_version = 4"); err != nil {
		t.Fatalf("PRAGMA user_version error = %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("database.Close() error = %v", err)
	}

	repository := NewSQLiteVerificationScenarioRepository(filepath.Dir(databasePath))
	if err := repository.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}

	database, err = sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer database.Close()

	var workspaceState string
	if err := database.QueryRowContext(context.Background(), `SELECT state FROM verification_workspaces WHERE profile_id = ? AND scenario_id = ?`, "profile-1", "scenario-1").Scan(&workspaceState); err != nil {
		t.Fatalf("verification workspace state query error = %v", err)
	}
	if workspaceState != "inactive" {
		t.Errorf("workspace state = %q, want %q", workspaceState, "inactive")
	}

	var activeRunCount int
	if err := database.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM verification_runs WHERE state IN ('prepared', 'running', 'canceling')`).Scan(&activeRunCount); err != nil {
		t.Fatalf("active verification run count query error = %v", err)
	}
	if activeRunCount != 0 {
		t.Errorf("active verification run count = %d, want 0", activeRunCount)
	}

	var currentWorkspaceCount int
	if err := database.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM current_verification_workspaces`).Scan(&currentWorkspaceCount); err != nil {
		t.Fatalf("current verification workspace count query error = %v", err)
	}
	if currentWorkspaceCount != 0 {
		t.Errorf("current verification workspace count = %d, want 0", currentWorkspaceCount)
	}

	var indexFound bool
	if err := database.QueryRowContext(context.Background(), `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'index' AND name = 'idx_verification_runs_active_per_scenario')`).Scan(&indexFound); err != nil {
		t.Fatalf("active verification run index query error = %v", err)
	}
	if !indexFound {
		t.Error("active verification run index = absent, want present")
	}

	var version int
	if err := database.QueryRowContext(context.Background(), "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("PRAGMA user_version query error = %v", err)
	}
	if version != 6 {
		t.Errorf("user_version = %d, want 6", version)
	}
}

// SQLiteシナリオDBバージョン5の実行結果移行検証
func TestSQLiteVerificationScenarioRepositoryInitializeMigratesVersion5DatabaseWithRunDetails(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), verificationScenarioDatabaseName)
	database, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	for _, statement := range []string{
		`CREATE TABLE scenarios (
			id TEXT PRIMARY KEY,
			profile_id TEXT NOT NULL,
			name TEXT NOT NULL,
			primary_table TEXT NOT NULL,
			definition_json TEXT NOT NULL,
			workspace_name TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE verification_workspaces (
			profile_id TEXT NOT NULL,
			scenario_id TEXT NOT NULL,
			workspace_name TEXT NOT NULL DEFAULT '',
			state TEXT NOT NULL,
			PRIMARY KEY (profile_id, scenario_id)
		)`,
		`CREATE TABLE verification_runs (
			id TEXT PRIMARY KEY,
			profile_id TEXT NOT NULL,
			scenario_id TEXT NOT NULL,
			state TEXT NOT NULL
		)`,
		`CREATE TABLE current_verification_workspaces (
			profile_id TEXT PRIMARY KEY,
			scenario_id TEXT NOT NULL
		)`,
		`CREATE UNIQUE INDEX idx_verification_runs_active_per_scenario ON verification_runs (profile_id, scenario_id) WHERE state IN ('prepared', 'running', 'canceling')`,
	} {
		if _, err := database.ExecContext(context.Background(), statement); err != nil {
			t.Fatalf("CREATE TABLE error = %v", err)
		}
	}
	if _, err := database.ExecContext(context.Background(), `INSERT INTO verification_runs (id, profile_id, scenario_id, state) VALUES (?, ?, ?, ?)`, "run-1", "profile-1", "scenario-1", "succeeded"); err != nil {
		t.Fatalf("INSERT profile-1 verification run error = %v", err)
	}
	if _, err := database.ExecContext(context.Background(), `INSERT INTO verification_runs (id, profile_id, scenario_id, state) VALUES (?, ?, ?, ?)`, "run-2", "profile-2", "scenario-2", "succeeded"); err != nil {
		t.Fatalf("INSERT profile-2 verification run error = %v", err)
	}
	if _, err := database.ExecContext(context.Background(), "PRAGMA user_version = 5"); err != nil {
		t.Fatalf("PRAGMA user_version error = %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("database.Close() error = %v", err)
	}

	repository := NewSQLiteVerificationScenarioRepository(filepath.Dir(databasePath))
	if err := repository.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}

	database, err = sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("sql.Open() after migration error = %v", err)
	}
	defer database.Close()
	var version int
	if err := database.QueryRowContext(context.Background(), "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("PRAGMA user_version query error = %v", err)
	}
	if version != 6 {
		t.Errorf("user_version = %d, want 6", version)
	}
	for _, table := range []string{
		"verification_run_phase_counts",
		"verification_run_measurements",
		"verification_run_observations",
		"verification_run_plan_summaries",
	} {
		var found bool
		if err := database.QueryRowContext(context.Background(), `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?)`, table).Scan(&found); err != nil {
			t.Fatalf("table existence query error = %v", err)
		}
		if !found {
			t.Errorf("table %q = absent, want present", table)
		}
	}

	got, found, err := repository.GetVerificationRun(context.Background(), "profile-1", "run-1")
	if err != nil {
		t.Fatalf("GetVerificationRun() error = %v", err)
	}
	if !found {
		t.Fatal("GetVerificationRun() found = false, want true")
	}
	want := domain.VerificationRun{
		RunID:         "run-1",
		ScenarioID:    "scenario-1",
		State:         "succeeded",
		PhaseCounts:   []domain.VerificationRunPhaseCount{},
		Measurements:  []domain.VerificationRunMeasurement{},
		Observations:  []domain.VerificationRunObservation{},
		PlanSummaries: []domain.VerificationRunPlanSummary{},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GetVerificationRun() = %#v, want %#v", got, want)
	}
	_, found, err = repository.GetVerificationRun(context.Background(), "profile-2", "run-1")
	if err != nil {
		t.Fatalf("GetVerificationRun() other profile error = %v", err)
	}
	if found {
		t.Error("GetVerificationRun() other profile found = true, want false")
	}
}

// SQLiteシナリオDB初期化検証
func TestSQLiteVerificationScenarioRepositoryInitialize(t *testing.T) {
	tests := []struct {
		name string
		open func(string, string) (*sql.DB, error)
		want string
	}{
		{
			name: "初期化に成功する",
			open: verificationScenarioScriptOpener("initialize-success", verificationScenarioDatabaseScript{
				query: verificationScenarioVersionRows(2),
			}),
		},
		{
			name: "データベースオープン失敗を返す",
			open: func(string, string) (*sql.DB, error) {
				return nil, errors.New("open failed")
			},
			want: "open verification scenario database",
		},
		{
			name: "マイグレーション読込失敗を返す",
			open: verificationScenarioScriptOpener("initialize-migration-query-error", verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					return nil, errors.New("version read failed")
				},
			}),
			want: "read verification scenario schema version",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withVerificationScenarioOpener(t, tt.open)
			repository := NewSQLiteVerificationScenarioRepository(t.TempDir())

			err := repository.Initialize(context.Background())
			if tt.want == "" {
				if err != nil {
					t.Errorf("Initialize() error = %v, want nil", err)
				}

				return
			}
			if !containsErrorText(err, tt.want) {
				t.Errorf("Initialize() error = %v, want text %q", err, tt.want)
			}
		})
	}
}

// 並行一覧取得時migration非実行検証
func TestSQLiteVerificationScenarioRepositoryListVerificationScenariosDoesNotMigrateConcurrently(t *testing.T) {
	var execCalls atomic.Int32
	withVerificationScenarioOpener(t, verificationScenarioScriptOpener("concurrent-list", verificationScenarioDatabaseScript{
		query: func(string) (driver.Rows, error) {
			return &verificationScenarioTestRows{
				columns: []string{
					"id",
					"name",
					"primary_table",
					"updated_at",
				},
			}, nil
		},
		exec: func(string) (driver.Result, error) {
			execCalls.Add(1)

			return driver.RowsAffected(1), nil
		},
	}))
	repository := NewSQLiteVerificationScenarioRepository(t.TempDir())
	errors := make(chan error, 2)

	for range 2 {
		go func() {
			_, err := repository.ListVerificationScenarios(context.Background(), "profile-1")
			errors <- err
		}()
	}
	for range 2 {
		if err := <-errors; err != nil {
			t.Errorf("ListVerificationScenarios() error = %v, want nil", err)
		}
	}
	if got := execCalls.Load(); got != 0 {
		t.Errorf("migration SQL execution count = %d, want 0", got)
	}
}

// 現在の検証ワークスペース永続化検証
func TestSQLiteVerificationScenarioRepositoryCurrentVerificationWorkspace(t *testing.T) {
	repository := newInitializedVerificationScenarioRepository(t)
	ctx := context.Background()
	if err := repository.SaveCurrentVerificationWorkspace(ctx, "profile-1", "scenario-1"); err != nil {
		t.Fatalf("SaveCurrentVerificationWorkspace() error = %v", err)
	}

	gotScenarioID, gotFound, err := repository.GetCurrentVerificationWorkspace(ctx, "profile-1")
	if err != nil {
		t.Fatalf("GetCurrentVerificationWorkspace() error = %v", err)
	}
	if !gotFound {
		t.Fatal("GetCurrentVerificationWorkspace() found = false, want true")
	}
	if gotScenarioID != "scenario-1" {
		t.Errorf("GetCurrentVerificationWorkspace() scenarioID = %q, want %q", gotScenarioID, "scenario-1")
	}

	if err := repository.SaveCurrentVerificationWorkspace(ctx, "profile-1", "scenario-2"); err != nil {
		t.Fatalf("SaveCurrentVerificationWorkspace() update error = %v", err)
	}
	gotScenarioID, gotFound, err = repository.GetCurrentVerificationWorkspace(ctx, "profile-1")
	if err != nil {
		t.Fatalf("GetCurrentVerificationWorkspace() after update error = %v", err)
	}
	if !gotFound || gotScenarioID != "scenario-2" {
		t.Errorf("GetCurrentVerificationWorkspace() after update = (%q, %v), want (%q, %v)", gotScenarioID, gotFound, "scenario-2", true)
	}

	if err := repository.DeleteCurrentVerificationWorkspace(ctx, "profile-1", "scenario-1"); err != nil {
		t.Fatalf("DeleteCurrentVerificationWorkspace() other scenario error = %v", err)
	}
	if err := repository.DeleteCurrentVerificationWorkspace(ctx, "profile-1", "scenario-2"); err != nil {
		t.Fatalf("DeleteCurrentVerificationWorkspace() error = %v", err)
	}
	_, gotFound, err = repository.GetCurrentVerificationWorkspace(ctx, "profile-1")
	if err != nil {
		t.Fatalf("GetCurrentVerificationWorkspace() after delete error = %v", err)
	}
	if gotFound {
		t.Error("GetCurrentVerificationWorkspace() found = true after delete, want false")
	}
}

// 起動時ワークスペース通常化検証
func TestSQLiteVerificationScenarioRepositoryInitializeResetsCurrentVerificationWorkspace(t *testing.T) {
	repository := newInitializedVerificationScenarioRepository(t)
	ctx := context.Background()
	if err := repository.SaveVerificationWorkspace(ctx, "profile-1", "scenario-1", "verification_orders", "test"); err != nil {
		t.Fatalf("SaveVerificationWorkspace() error = %v", err)
	}
	if err := repository.SaveCurrentVerificationWorkspace(ctx, "profile-1", "scenario-1"); err != nil {
		t.Fatalf("SaveCurrentVerificationWorkspace() error = %v", err)
	}
	if err := repository.CreateVerificationRun(ctx, "profile-1", "scenario-1", "run-1"); err != nil {
		t.Fatalf("CreateVerificationRun() error = %v", err)
	}
	if _, err := repository.UpdateVerificationRunState(ctx, "profile-1", "run-1", "running"); err != nil {
		t.Fatalf("UpdateVerificationRunState() error = %v", err)
	}
	if err := repository.Initialize(ctx); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}

	_, found, err := repository.GetCurrentVerificationWorkspace(ctx, "profile-1")
	if err != nil {
		t.Fatalf("GetCurrentVerificationWorkspace() error = %v", err)
	}
	if found {
		t.Error("GetCurrentVerificationWorkspace() found = true, want false")
	}
	workspaceState, _, workspaceFound, err := repository.GetVerificationWorkspace(ctx, "profile-1", "scenario-1")
	if err != nil {
		t.Fatalf("GetVerificationWorkspace() error = %v", err)
	}
	if !workspaceFound {
		t.Fatal("GetVerificationWorkspace() found = false, want true")
	}
	if workspaceState != "inactive" {
		t.Errorf("GetVerificationWorkspace() state = %q, want %q", workspaceState, "inactive")
	}
	_, runState, runFound, err := repository.GetVerificationRunState(ctx, "profile-1", "run-1")
	if err != nil {
		t.Fatalf("GetVerificationRun() error = %v", err)
	}
	if !runFound {
		t.Fatal("GetVerificationRun() found = false, want true")
	}
	if runState != "canceled" {
		t.Errorf("GetVerificationRun() state = %q, want %q", runState, "canceled")
	}
}

// 実行中の検証run取得検証
func TestSQLiteVerificationScenarioRepositoryGetActiveVerificationRun(t *testing.T) {
	repository := newInitializedVerificationScenarioRepository(t)
	ctx := context.Background()
	if err := repository.CreateVerificationRun(ctx, "profile-1", "scenario-1", "run-prepared"); err != nil {
		t.Fatalf("CreateVerificationRun() error = %v", err)
	}
	runID, state, found, err := repository.GetActiveVerificationRun(ctx, "profile-1", "scenario-1")
	if err != nil {
		t.Fatalf("GetActiveVerificationRun() error = %v", err)
	}
	if !found {
		t.Fatal("GetActiveVerificationRun() found = false, want true")
	}
	if runID != "run-prepared" {
		t.Errorf("GetActiveVerificationRun() runID = %q, want %q", runID, "run-prepared")
	}
	if state != "prepared" {
		t.Errorf("GetActiveVerificationRun() state = %q, want %q", state, "prepared")
	}
	if _, err := repository.UpdateVerificationRunState(ctx, "profile-1", "run-prepared", "canceled"); err != nil {
		t.Fatalf("UpdateVerificationRunState() completion error = %v", err)
	}
	if err := repository.CreateVerificationRun(ctx, "profile-1", "scenario-1", "run-running"); err != nil {
		t.Fatalf("CreateVerificationRun() second error = %v", err)
	}
	if _, err := repository.UpdateVerificationRunState(ctx, "profile-1", "run-running", "running"); err != nil {
		t.Fatalf("UpdateVerificationRunState() error = %v", err)
	}
	err = repository.CreateVerificationRun(ctx, "profile-1", "scenario-1", "run-duplicate")
	if err == nil {
		t.Fatal("CreateVerificationRun() duplicate error = nil, want non-nil")
	}
	if !errors.Is(err, apperr.ErrVerificationRunAlreadyActive) {
		t.Errorf("CreateVerificationRun() duplicate error = %v, want active run constraint error", err)
	}
	if _, err := repository.UpdateVerificationRunState(ctx, "profile-1", "run-running", "succeeded"); err != nil {
		t.Fatalf("UpdateVerificationRunState() second completion error = %v", err)
	}
	err = repository.CreateVerificationRun(ctx, "profile-1", "scenario-1", "run-running")
	if err == nil {
		t.Fatal("CreateVerificationRun() duplicate ID error = nil, want non-nil")
	}
	if errors.Is(err, apperr.ErrVerificationRunAlreadyActive) {
		t.Errorf("CreateVerificationRun() duplicate ID error = %v, want non-active run error", err)
	}
	_, _, found, err = repository.GetActiveVerificationRun(ctx, "profile-1", "scenario-1")
	if err != nil {
		t.Fatalf("GetActiveVerificationRun() after completion error = %v", err)
	}
	if found {
		t.Error("GetActiveVerificationRun() found = true after completion, want false")
	}
}

// SQLite検証実行結果保存・取得検証
func TestSQLiteVerificationScenarioRepositorySaveAndGetVerificationRun(t *testing.T) {
	repository := NewSQLiteVerificationScenarioRepository(t.TempDir())
	ctx := context.Background()
	if err := repository.Initialize(ctx); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	if err := repository.CreateVerificationRun(ctx, "profile-1", "scenario-1", "run-1"); err != nil {
		t.Fatalf("CreateVerificationRun() error = %v", err)
	}
	estimatedRows := 10
	actualRows := 12
	want := domain.VerificationRun{
		RunID:      "run-1",
		ScenarioID: "scenario-1",
		State:      "prepared",
		PhaseCounts: []domain.VerificationRunPhaseCount{
			{
				Phase:     "insert",
				Completed: 3,
				Total:     4,
				Succeeded: 3,
				Failed:    1,
			},
		},
		Measurements: []domain.VerificationRunMeasurement{
			{
				Name:                "select-orders",
				ElapsedMilliseconds: 25,
				RowCount:            12,
			},
		},
		Observations: []domain.VerificationRunObservation{
			{
				Kind:    "estimated-actual-rows",
				Message: "推定行数と実測行数が異なります",
			},
		},
		PlanSummaries: []domain.VerificationRunPlanSummary{
			{
				Operation:     "select-orders",
				NodeType:      "index scan",
				EstimatedRows: &estimatedRows,
				ActualRows:    &actualRows,
				UsesIndex:     true,
			},
			{
				Operation: "analyze-orders",
				NodeType:  "table scan",
				UsesIndex: false,
			},
		},
	}
	saved, err := repository.SaveVerificationRunResult(ctx, "profile-1", want)
	if err != nil {
		t.Fatalf("SaveVerificationRunResult() error = %v", err)
	}
	if !saved {
		t.Fatal("SaveVerificationRunResult() saved = false, want true")
	}

	got, found, err := repository.GetVerificationRun(ctx, "profile-1", "run-1")
	if err != nil {
		t.Fatalf("GetVerificationRun() error = %v", err)
	}
	if !found {
		t.Fatal("GetVerificationRun() found = false, want true")
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GetVerificationRun() = %#v, want %#v", got, want)
	}

	_, found, err = repository.GetVerificationRun(ctx, "profile-2", "run-1")
	if err != nil {
		t.Fatalf("GetVerificationRun() other profile error = %v", err)
	}
	if found {
		t.Error("GetVerificationRun() other profile found = true, want false")
	}
}

// SQLite検証実行結果保存の所有権検証
func TestSQLiteVerificationScenarioRepositorySaveVerificationRunResultOwnership(t *testing.T) {
	tests := []struct {
		name      string
		profileID string
		runID     string
		scenario  string
	}{
		{
			name:      "別プロファイルを拒否する",
			profileID: "profile-2",
			runID:     "run-1",
			scenario:  "scenario-1",
		},
		{
			name:      "別シナリオを拒否する",
			profileID: "profile-1",
			runID:     "run-1",
			scenario:  "scenario-2",
		},
		{
			name:      "未発見のrunを拒否する",
			profileID: "profile-1",
			runID:     "run-2",
			scenario:  "scenario-1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := newInitializedVerificationScenarioRepository(t)
			ctx := context.Background()
			if err := repository.CreateVerificationRun(ctx, "profile-1", "scenario-1", "run-1"); err != nil {
				t.Fatalf("CreateVerificationRun() error = %v", err)
			}

			saved, err := repository.SaveVerificationRunResult(ctx, tt.profileID, domain.VerificationRun{
				RunID:      tt.runID,
				ScenarioID: tt.scenario,
			})
			if err != nil {
				t.Fatalf("SaveVerificationRunResult() error = %v", err)
			}
			if saved {
				t.Error("SaveVerificationRunResult() saved = true, want false")
			}
		})
	}
}

// SQLite検証実行結果保存障害検証
func TestSQLiteVerificationScenarioRepositorySaveVerificationRunResultFailures(t *testing.T) {
	tests := []struct {
		name string
		open func(string, string) (*sql.DB, error)
		want string
	}{
		{
			name: "データベースオープン障害",
			open: func(string, string) (*sql.DB, error) {
				return nil, errors.New("open failed")
			},
			want: "open verification scenario database",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withVerificationScenarioOpener(t, tt.open)

			_, err := NewSQLiteVerificationScenarioRepository(t.TempDir()).SaveVerificationRunResult(context.Background(), "profile-1", domain.VerificationRun{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
			})
			if !containsErrorText(err, tt.want) {
				t.Errorf("SaveVerificationRunResult() error = %v, want text %q", err, tt.want)
			}
		})
	}
}

// SQLite検証実行結果保存の分岐障害検証
func TestSQLiteVerificationScenarioRepositorySaveVerificationRunResultErrorBranches(t *testing.T) {
	tests := []struct {
		name   string
		run    domain.VerificationRun
		script verificationScenarioDatabaseScript
		want   string
	}{
		{
			name: "トランザクション開始障害",
			run: domain.VerificationRun{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
			},
			script: verificationScenarioDatabaseScript{
				begin: func() (driver.Tx, error) {
					return nil, errors.New("begin failed")
				},
			},
			want: "begin verification run result save",
		},
		{
			name: "所有権確認障害",
			run: domain.VerificationRun{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
			},
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioQueryFailure,
			},
			want: "check verification run result ownership",
		},
		{
			name: "既存明細削除障害",
			run: domain.VerificationRun{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
			},
			script: verificationRunResultSaveFailureScript("DELETE FROM verification_run_phase_counts"),
			want:   "clear verification run result",
		},
		{
			name: "段階集計保存障害",
			run: domain.VerificationRun{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
				PhaseCounts: []domain.VerificationRunPhaseCount{
					{
						Phase: "insert",
					},
				},
			},
			script: verificationRunResultSaveFailureScript("INSERT INTO verification_run_phase_counts"),
			want:   "save verification run phase count",
		},
		{
			name: "計測保存障害",
			run: domain.VerificationRun{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
				Measurements: []domain.VerificationRunMeasurement{
					{
						Name: "select-orders",
					},
				},
			},
			script: verificationRunResultSaveFailureScript("INSERT INTO verification_run_measurements"),
			want:   "save verification run measurement",
		},
		{
			name: "観測保存障害",
			run: domain.VerificationRun{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
				Observations: []domain.VerificationRunObservation{
					{
						Kind: "warning",
					},
				},
			},
			script: verificationRunResultSaveFailureScript("INSERT INTO verification_run_observations"),
			want:   "save verification run observation",
		},
		{
			name: "実行計画要約保存障害",
			run: domain.VerificationRun{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
				PlanSummaries: []domain.VerificationRunPlanSummary{
					{
						Operation: "select-orders",
					},
				},
			},
			script: verificationRunResultSaveFailureScript("INSERT INTO verification_run_plan_summaries"),
			want:   "save verification run plan summary",
		},
		{
			name: "トランザクション確定障害",
			run: domain.VerificationRun{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
			},
			script: verificationScenarioDatabaseScript{
				query: verificationRunResultOwnershipRows,
				begin: func() (driver.Tx, error) {
					return verificationScenarioTestTransaction{commitErr: errors.New("commit failed")}, nil
				},
			},
			want: "commit verification run result save",
		},
	}

	for index, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withVerificationScenarioOpener(t, verificationScenarioScriptOpener(fmt.Sprintf("save-result-error-%d", index), tt.script))

			_, err := NewSQLiteVerificationScenarioRepository(t.TempDir()).SaveVerificationRunResult(context.Background(), "profile-1", tt.run)
			if !containsErrorText(err, tt.want) {
				t.Errorf("SaveVerificationRunResult() error = %v, want text %q", err, tt.want)
			}
		})
	}
}

// 検証実行結果保存障害用スクリプト生成
func verificationRunResultSaveFailureScript(failQuery string) verificationScenarioDatabaseScript {
	return verificationScenarioDatabaseScript{
		query: verificationRunResultOwnershipRows,
		exec: func(query string) (driver.Result, error) {
			if containsErrorTextValue(query, failQuery) {
				return nil, errors.New("save failed")
			}

			return driver.RowsAffected(1), nil
		},
	}
}

// 検証実行結果所有権確認行生成
func verificationRunResultOwnershipRows(string) (driver.Rows, error) {
	return &verificationScenarioTestRows{
		columns: []string{"EXISTS(SELECT 1)"},
		values: [][]driver.Value{
			{true},
		},
	}, nil
}

// SQLite検証実行結果保存取消検証
func TestSQLiteVerificationScenarioRepositorySaveVerificationRunResultRollsBack(t *testing.T) {
	// 途中INSERT失敗後の旧明細保持は、実SQLiteのトリガーと保存順序に依存するため単一ケースで検証する。
	repository := newInitializedVerificationScenarioRepository(t)
	ctx := context.Background()
	if err := repository.CreateVerificationRun(ctx, "profile-1", "scenario-1", "run-1"); err != nil {
		t.Fatalf("CreateVerificationRun() error = %v", err)
	}
	oldRun := domain.VerificationRun{
		RunID:      "run-1",
		ScenarioID: "scenario-1",
		State:      "prepared",
		PhaseCounts: []domain.VerificationRunPhaseCount{
			{
				Phase:     "old",
				Completed: 1,
				Total:     1,
				Succeeded: 1,
			},
		},
		Measurements:  []domain.VerificationRunMeasurement{},
		Observations:  []domain.VerificationRunObservation{},
		PlanSummaries: []domain.VerificationRunPlanSummary{},
	}
	if saved, err := repository.SaveVerificationRunResult(ctx, "profile-1", oldRun); err != nil || !saved {
		t.Fatalf("SaveVerificationRunResult() = (%v, %v), want (true, nil)", saved, err)
	}
	database, err := sql.Open("sqlite", repository.databasePath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	if _, err := database.ExecContext(ctx, `CREATE TRIGGER reject_verification_run_phase_count BEFORE INSERT ON verification_run_phase_counts WHEN NEW.phase = 'fail' BEGIN SELECT RAISE(ABORT, 'phase insert failed'); END`); err != nil {
		_ = database.Close()
		t.Fatalf("CREATE TRIGGER error = %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("database.Close() error = %v", err)
	}

	_, err = repository.SaveVerificationRunResult(ctx, "profile-1", domain.VerificationRun{
		RunID:      "run-1",
		ScenarioID: "scenario-1",
		State:      "prepared",
		PhaseCounts: []domain.VerificationRunPhaseCount{
			{
				Phase: "fail",
			},
		},
	})
	if !containsErrorText(err, "save verification run phase count") {
		t.Errorf("SaveVerificationRunResult() error = %v, want phase save error", err)
	}

	got, found, err := repository.GetVerificationRun(ctx, "profile-1", "run-1")
	if err != nil {
		t.Fatalf("GetVerificationRun() error = %v", err)
	}
	if !found {
		t.Fatal("GetVerificationRun() found = false, want true")
	}
	if !reflect.DeepEqual(got, oldRun) {
		t.Errorf("GetVerificationRun() = %#v, want %#v", got, oldRun)
	}
}

// SQLite検証実行詳細取得障害検証
func TestSQLiteVerificationScenarioRepositoryGetVerificationRunErrors(t *testing.T) {
	tests := []struct {
		name string
		open func(string, string) (*sql.DB, error)
		want string
	}{
		{
			name: "データベースオープン障害",
			open: func(string, string) (*sql.DB, error) {
				return nil, errors.New("open failed")
			},
			want: "open verification scenario database",
		},
		{
			name: "親run取得障害",
			open: verificationScenarioScriptOpener("run-detail-query-error", verificationScenarioDatabaseScript{
				query: verificationScenarioQueryFailure,
			}),
			want: "query verification run detail",
		},
		{
			name: "結果明細取得障害",
			open: verificationScenarioScriptOpener("run-detail-load-error", verificationScenarioDatabaseScript{
				query: func(query string) (driver.Rows, error) {
					if containsErrorTextValue(query, "SELECT id, scenario_id, state FROM verification_runs") {
						return &verificationScenarioTestRows{
							columns: []string{
								"id",
								"scenario_id",
								"state",
							},
							values: [][]driver.Value{
								{
									"run-1",
									"scenario-1",
									"succeeded",
								},
							},
						}, nil
					}

					return nil, errors.New("detail query failed")
				},
			}),
			want: "query verification run phase counts",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withVerificationScenarioOpener(t, tt.open)

			_, _, err := NewSQLiteVerificationScenarioRepository(t.TempDir()).GetVerificationRun(context.Background(), "profile-1", "run-1")
			if !containsErrorText(err, tt.want) {
				t.Errorf("GetVerificationRun() error = %v, want text %q", err, tt.want)
			}
		})
	}
}

// 検証実行詳細読込の明細別障害検証
func TestLoadVerificationRunDetailsErrors(t *testing.T) {
	tests := []struct {
		name        string
		targetTable string
		failure     string
		rows        *verificationScenarioTestRows
		want        string
	}{
		{
			name:        "段階集計取得失敗",
			targetTable: "verification_run_phase_counts",
			failure:     "query",
			want:        "query verification run phase counts",
		},
		{
			name:        "段階集計読取失敗",
			targetTable: "verification_run_phase_counts",
			failure:     "scan",
			rows:        verificationRunDetailRows("verification_run_phase_counts", []driver.Value{nil}),
			want:        "scan verification run phase count",
		},
		{
			name:        "段階集計反復失敗",
			targetTable: "verification_run_phase_counts",
			failure:     "iterate",
			rows: &verificationScenarioTestRows{
				columns: verificationRunDetailRows("verification_run_phase_counts", nil).columns,
				nextErr: errors.New("phase iteration failed"),
			},
			want: "iterate verification run phase counts",
		},
		{
			name:        "計測取得失敗",
			targetTable: "verification_run_measurements",
			failure:     "query",
			want:        "query verification run measurements",
		},
		{
			name:        "計測読取失敗",
			targetTable: "verification_run_measurements",
			failure:     "scan",
			rows:        verificationRunDetailRows("verification_run_measurements", []driver.Value{nil}),
			want:        "scan verification run measurement",
		},
		{
			name:        "計測反復失敗",
			targetTable: "verification_run_measurements",
			failure:     "iterate",
			rows: &verificationScenarioTestRows{
				columns: verificationRunDetailRows("verification_run_measurements", nil).columns,
				nextErr: errors.New("measurement iteration failed"),
			},
			want: "iterate verification run measurements",
		},
		{
			name:        "観測取得失敗",
			targetTable: "verification_run_observations",
			failure:     "query",
			want:        "query verification run observations",
		},
		{
			name:        "観測読取失敗",
			targetTable: "verification_run_observations",
			failure:     "scan",
			rows:        verificationRunDetailRows("verification_run_observations", []driver.Value{nil}),
			want:        "scan verification run observation",
		},
		{
			name:        "観測反復失敗",
			targetTable: "verification_run_observations",
			failure:     "iterate",
			rows: &verificationScenarioTestRows{
				columns: verificationRunDetailRows("verification_run_observations", nil).columns,
				nextErr: errors.New("observation iteration failed"),
			},
			want: "iterate verification run observations",
		},
		{
			name:        "実行計画要約取得失敗",
			targetTable: "verification_run_plan_summaries",
			failure:     "query",
			want:        "query verification run plan summaries",
		},
		{
			name:        "実行計画要約読取失敗",
			targetTable: "verification_run_plan_summaries",
			failure:     "scan",
			rows:        verificationRunDetailRows("verification_run_plan_summaries", []driver.Value{nil}),
			want:        "scan verification run plan summary",
		},
		{
			name:        "実行計画要約反復失敗",
			targetTable: "verification_run_plan_summaries",
			failure:     "iterate",
			rows: &verificationScenarioTestRows{
				columns: verificationRunDetailRows("verification_run_plan_summaries", nil).columns,
				nextErr: errors.New("plan iteration failed"),
			},
			want: "iterate verification run plan summaries",
		},
	}

	for index, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database := openVerificationScenarioTestDatabase(t, fmt.Sprintf("run-detail-errors-%d", index), verificationScenarioDatabaseScript{
				query: func(query string) (driver.Rows, error) {
					if containsErrorTextValue(query, tt.targetTable) {
						if tt.failure == "query" {
							return nil, errors.New("detail query failed")
						}

						return tt.rows, nil
					}

					return verificationRunDetailRowsForQuery(query), nil
				},
			})
			defer database.Close()

			err := loadVerificationRunDetails(context.Background(), database, &domain.VerificationRun{RunID: "run-1"})
			if !containsErrorText(err, tt.want) {
				t.Errorf("loadVerificationRunDetails() error = %v, want text %q", err, tt.want)
			}
		})
	}
}

// SQLite検証実行中断状態の条件付き更新検証
func TestSQLiteVerificationScenarioRepositoryCancelVerificationRun(t *testing.T) {
	tests := []struct {
		name         string
		initialState string
		wantUpdated  bool
		wantState    string
	}{
		{
			name:        "preparedを中断受付へ更新する",
			wantUpdated: true,
			wantState:   "canceling",
		},
		{
			name:         "runningを中断受付へ更新する",
			initialState: "running",
			wantUpdated:  true,
			wantState:    "canceling",
		},
		{
			name:         "完了状態を中断受付で上書きしない",
			initialState: "succeeded",
			wantState:    "succeeded",
		},
		{
			name:         "失敗状態を中断受付で上書きしない",
			initialState: "failed",
			wantState:    "failed",
		},
		{
			name:         "中断済み状態を中断受付で上書きしない",
			initialState: "canceled",
			wantState:    "canceled",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := newInitializedVerificationScenarioRepository(t)
			ctx := context.Background()
			if err := repository.CreateVerificationRun(ctx, "profile-1", "scenario-1", "run-1"); err != nil {
				t.Fatalf("CreateVerificationRun() error = %v", err)
			}
			if tt.initialState != "" {
				updated, err := repository.UpdateVerificationRunState(ctx, "profile-1", "run-1", tt.initialState)
				if err != nil {
					t.Fatalf("UpdateVerificationRunState() error = %v", err)
				}
				if !updated {
					t.Fatal("UpdateVerificationRunState() updated = false, want true")
				}
			}

			gotUpdated, err := repository.CancelVerificationRun(ctx, "profile-1", "run-1")
			if err != nil {
				t.Fatalf("CancelVerificationRun() error = %v", err)
			}
			if gotUpdated != tt.wantUpdated {
				t.Errorf("CancelVerificationRun() updated = %v, want %v", gotUpdated, tt.wantUpdated)
			}

			_, gotState, found, err := repository.GetVerificationRunState(ctx, "profile-1", "run-1")
			if err != nil {
				t.Fatalf("GetVerificationRun() error = %v", err)
			}
			if !found {
				t.Fatal("GetVerificationRun() found = false, want true")
			}
			if gotState != tt.wantState {
				t.Errorf("GetVerificationRun() state = %q, want %q", gotState, tt.wantState)
			}
		})
	}
}

// SQLite検証実行終端化と結果保存の原子性検証
func TestSQLiteVerificationScenarioRepositoryFinishVerificationRun(t *testing.T) {
	tests := []struct {
		name         string
		initialState string
		requested    string
		wantState    string
		wantSaved    bool
	}{
		{
			name:      "実行中を成功として結果と共に保存する",
			requested: "succeeded",
			wantState: "succeeded",
			wantSaved: true,
		},
		{
			name:         "中断受付済みをキャンセルとして結果と共に保存する",
			initialState: "canceling",
			requested:    "succeeded",
			wantState:    "canceled",
			wantSaved:    true,
		},
		{
			name:         "終端済みを上書きしない",
			initialState: "failed",
			requested:    "succeeded",
			wantSaved:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := newInitializedVerificationScenarioRepository(t)
			ctx := context.Background()
			if err := repository.CreateVerificationRun(ctx, "profile-1", "scenario-1", "run-1"); err != nil {
				t.Fatalf("CreateVerificationRun() error = %v", err)
			}
			if tt.initialState != "" {
				updated, err := repository.UpdateVerificationRunState(ctx, "profile-1", "run-1", tt.initialState)
				if err != nil {
					t.Fatalf("UpdateVerificationRunState() error = %v", err)
				}
				if !updated {
					t.Fatal("UpdateVerificationRunState() updated = false, want true")
				}
			}

			gotState, gotSaved, err := repository.FinishVerificationRun(ctx, "profile-1", domain.VerificationRun{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
				State:      tt.requested,
				PhaseCounts: []domain.VerificationRunPhaseCount{
					{
						Phase:     "measure",
						Completed: 1,
						Total:     1,
						Succeeded: 1,
					},
				},
			})
			if err != nil {
				t.Fatalf("FinishVerificationRun() error = %v", err)
			}
			if gotSaved != tt.wantSaved {
				t.Errorf("FinishVerificationRun() saved = %v, want %v", gotSaved, tt.wantSaved)
			}
			if !tt.wantSaved {
				return
			}
			if gotState != tt.wantState {
				t.Errorf("FinishVerificationRun() state = %q, want %q", gotState, tt.wantState)
			}
			got, found, err := repository.GetVerificationRun(ctx, "profile-1", "run-1")
			if err != nil {
				t.Fatalf("GetVerificationRun() error = %v", err)
			}
			if !found {
				t.Fatal("GetVerificationRun() found = false, want true")
			}
			if got.State != tt.wantState {
				t.Errorf("State = %q, want %q", got.State, tt.wantState)
			}
			if len(got.PhaseCounts) != 1 {
				t.Errorf("PhaseCounts length = %d, want 1", len(got.PhaseCounts))
			}
		})
	}
}

// SQLite検証実行終端化の失敗分岐検証
func TestSQLiteVerificationScenarioRepositoryFinishVerificationRunFailures(t *testing.T) {
	tests := []struct {
		name   string
		opener func(string, string) (*sql.DB, error)
		want   string
	}{
		{
			name: "DBオープン失敗",
			opener: func(string, string) (*sql.DB, error) {
				return nil, errors.New("open failed")
			},
			want: "open verification scenario database",
		},
		{
			name: "接続取得失敗",
			opener: func(string, string) (*sql.DB, error) {
				database := openVerificationScenarioTestDatabase(nil, "finish-connection-failure", verificationScenarioDatabaseScript{})
				if err := database.Close(); err != nil {
					return nil, err
				}

				return database, nil
			},
			want: "acquire verification run finish connection",
		},
		{
			name: "即時トランザクション開始失敗",
			opener: verificationScenarioScriptOpener("finish-begin-failure", verificationScenarioDatabaseScript{
				exec: func(string) (driver.Result, error) {
					return nil, errors.New("begin failed")
				},
			}),
			want: "begin immediate verification run finish",
		},
		{
			name: "状態読込失敗",
			opener: verificationScenarioScriptOpener("finish-query-failure", verificationScenarioDatabaseScript{
				query: verificationScenarioQueryFailure,
			}),
			want: "query verification run state",
		},
		{
			name: "対象runなし",
			opener: verificationScenarioScriptOpener("finish-not-found", verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					return &verificationScenarioTestRows{columns: []string{"state"}}, nil
				},
			}),
			want: "",
		},
		{
			name: "状態更新失敗",
			opener: verificationScenarioScriptOpener("finish-update-failure", verificationScenarioDatabaseScript{
				query: verificationScenarioFinishStateRows,
				exec:  verificationScenarioFinishExecFailure("UPDATE verification_runs", "update failed"),
			}),
			want: "finish verification run state",
		},
		{
			name: "状態更新件数取得失敗",
			opener: verificationScenarioScriptOpener("finish-rows-affected-failure", verificationScenarioDatabaseScript{
				query: verificationScenarioFinishStateRows,
				exec: func(query string) (driver.Result, error) {
					if strings.HasPrefix(query, "UPDATE verification_runs") {
						return verificationScenarioTestResult{rowsAffectedErr: errors.New("rows affected failed")}, nil
					}

					return driver.RowsAffected(1), nil
				},
			}),
			want: "count finished verification runs",
		},
		{
			name: "状態競合で更新なし",
			opener: verificationScenarioScriptOpener("finish-not-updated", verificationScenarioDatabaseScript{
				query: verificationScenarioFinishStateRows,
				exec: func(query string) (driver.Result, error) {
					if strings.HasPrefix(query, "UPDATE verification_runs") {
						return driver.RowsAffected(0), nil
					}

					return driver.RowsAffected(1), nil
				},
			}),
			want: "",
		},
		{
			name: "結果所有確認失敗",
			opener: verificationScenarioScriptOpener("finish-result-ownership-failure", verificationScenarioDatabaseScript{
				query: func(query string) (driver.Rows, error) {
					if strings.HasPrefix(query, "SELECT state") {
						return verificationScenarioFinishStateRows(query)
					}

					return nil, errors.New("ownership failed")
				},
			}),
			want: "check verification run result ownership",
		},
		{
			name: "結果削除失敗",
			opener: verificationScenarioScriptOpener("finish-result-clear-failure", verificationScenarioDatabaseScript{
				query: verificationScenarioFinishStateAndExistsRows,
				exec:  verificationScenarioFinishExecFailure("DELETE FROM verification_run_phase_counts", "clear failed"),
			}),
			want: "clear verification run result",
		},
		{
			name: "確定失敗",
			opener: verificationScenarioScriptOpener("finish-commit-failure", verificationScenarioDatabaseScript{
				query: verificationScenarioFinishStateAndExistsRows,
				exec:  verificationScenarioFinishExecFailure("COMMIT", "commit failed"),
			}),
			want: "commit verification run finish",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withVerificationScenarioOpener(t, tt.opener)
			repository := &SQLiteVerificationScenarioRepository{databasePath: "finish-failure"}

			_, _, err := repository.FinishVerificationRun(context.Background(), "profile-1", domain.VerificationRun{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
				State:      "succeeded",
			})
			if tt.want == "" {
				if err != nil {
					t.Errorf("FinishVerificationRun() error = %v, want nil", err)
				}

				return
			}
			if err == nil {
				t.Fatalf("FinishVerificationRun() error = nil, want %q", tt.want)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("FinishVerificationRun() error = %v, want contains %q", err, tt.want)
			}
		})
	}
}

// SQLite検証実行終端化の書込み競合リトライ検証
func TestSQLiteVerificationScenarioRepositoryFinishVerificationRunBusyRetry(t *testing.T) {
	tests := []struct {
		name        string
		cancelAfter time.Duration
		wantContain string
	}{
		{
			name:        "コンテキスト期限でリトライを中断する",
			cancelAfter: verificationRunFinishBeginRetryDelay / 2,
			wantContain: "context canceled",
		},
		{
			name:        "有限回数のリトライ後に書込み競合を返す",
			wantContain: "SQLite busy after",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := newInitializedVerificationScenarioRepository(t)
			ctx := context.Background()
			if err := repository.CreateVerificationRun(ctx, "profile-1", "scenario-1", "run-1"); err != nil {
				t.Fatalf("CreateVerificationRun() error = %v", err)
			}

			database, err := sql.Open("sqlite", repository.databasePath)
			if err != nil {
				t.Fatalf("sql.Open() error = %v", err)
			}
			defer database.Close()
			connection, err := database.Conn(ctx)
			if err != nil {
				t.Fatalf("database.Conn() error = %v", err)
			}
			defer connection.Close()
			if _, err := connection.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
				t.Fatalf("BEGIN IMMEDIATE error = %v", err)
			}
			defer func() { _, _ = connection.ExecContext(context.Background(), "ROLLBACK") }()

			finishRun := func(finishContext context.Context) error {
				_, _, finishErr := repository.FinishVerificationRun(finishContext, "profile-1", domain.VerificationRun{
					RunID:      "run-1",
					ScenarioID: "scenario-1",
					State:      "succeeded",
				})

				return finishErr
			}
			if tt.cancelAfter == 0 {
				err = finishRun(ctx)
			} else {
				finishContext, cancel := context.WithCancel(ctx)
				finished := make(chan error, 1)
				go func() { finished <- finishRun(finishContext) }()
				time.Sleep(tt.cancelAfter)
				cancel()
				err = <-finished
			}
			if err == nil {
				t.Fatalf("FinishVerificationRun() error = nil, want contains %q", tt.wantContain)
			}
			if !strings.Contains(err.Error(), tt.wantContain) {
				t.Errorf("FinishVerificationRun() error = %v, want contains %q", err, tt.wantContain)
			}
		})
	}
}

// SQLite検証実行終端化と中断受付の競合検証
// テーブル化しない理由: 中断受付、書込み競合、結果保存を一続きで確認するため。
func TestSQLiteVerificationScenarioRepositoryFinishVerificationRunAndCancelVerificationRun(t *testing.T) {
	repository := newInitializedVerificationScenarioRepository(t)
	ctx := context.Background()
	if err := repository.CreateVerificationRun(ctx, "profile-1", "scenario-1", "run-1"); err != nil {
		t.Fatalf("CreateVerificationRun() error = %v", err)
	}
	if updated, err := repository.CancelVerificationRun(ctx, "profile-1", "run-1"); err != nil {
		t.Fatalf("CancelVerificationRun() error = %v", err)
	} else if !updated {
		t.Fatal("CancelVerificationRun() updated = false, want true")
	}

	database, err := sql.Open("sqlite", repository.databasePath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer database.Close()
	connection, err := database.Conn(ctx)
	if err != nil {
		t.Fatalf("database.Conn() error = %v", err)
	}
	defer connection.Close()
	if _, err := connection.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatalf("BEGIN IMMEDIATE error = %v", err)
	}
	defer func() { _, _ = connection.ExecContext(context.Background(), "ROLLBACK") }()

	finished := make(chan error, 1)
	go func() {
		_, _, err := repository.FinishVerificationRun(ctx, "profile-1", domain.VerificationRun{
			RunID:      "run-1",
			ScenarioID: "scenario-1",
			State:      "succeeded",
			PhaseCounts: []domain.VerificationRunPhaseCount{
				{
					Phase:     "measure",
					Completed: 1,
					Total:     1,
					Succeeded: 1,
				},
			},
		})
		finished <- err
	}()

	// 終端化の最初の即時トランザクション開始を競合させ、有限リトライを通す。
	time.Sleep(verificationRunFinishBeginRetryDelay * 2)
	if _, err := connection.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatalf("ROLLBACK error = %v", err)
	}

	if err := <-finished; err != nil {
		t.Fatalf("FinishVerificationRun() error = %v", err)
	}
	_, state, found, err := repository.GetVerificationRunState(ctx, "profile-1", "run-1")
	if err != nil {
		t.Fatalf("GetVerificationRunState() error = %v", err)
	}
	if !found {
		t.Fatal("GetVerificationRunState() found = false, want true")
	}
	if state != "canceled" {
		t.Errorf("GetVerificationRunState() state = %q, want canceled", state)
	}
	got, found, err := repository.GetVerificationRun(ctx, "profile-1", "run-1")
	if err != nil {
		t.Fatalf("GetVerificationRun() error = %v", err)
	}
	if !found {
		t.Fatal("GetVerificationRun() found = false, want true")
	}
	if got.State != "canceled" {
		t.Errorf("GetVerificationRun() State = %q, want canceled", got.State)
	}
	if gotPhaseCount := len(got.PhaseCounts); gotPhaseCount != 1 {
		t.Errorf("GetVerificationRun() PhaseCounts length = %d, want 1", gotPhaseCount)
	}
}

// 実行中run一意制約以外の判定検証
func TestIsActiveVerificationRunConstraintError(t *testing.T) {
	// 単一の非SQLiteエラーだけを確認するため、テーブル駆動にしない。
	if got := isActiveVerificationRunConstraintError(errors.New("write failed")); got {
		t.Error("isActiveVerificationRunConstraintError() = true, want false")
	}
}

// シナリオDBマイグレーション分岐検証
func TestMigrateVerificationScenarioDatabase(t *testing.T) {
	tests := []struct {
		name   string
		script verificationScenarioDatabaseScript
		want   string
	}{
		{
			name: "既存バージョン5を維持する",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioVersionRows(5),
			},
		},
		{
			name: "バージョン0を最新化する",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioVersionRows(0),
			},
		},
		{
			name: "バージョン2を最新化する",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioVersionRows(2),
			},
		},
		{
			name: "バージョン3を最新化する",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioVersionRows(3),
			},
		},
		{
			name: "バージョン4を最新化する",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioVersionRows(4),
			},
		},
		{
			name: "未対応バージョンを拒否する",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioVersionRows(7),
			},
			want: "unsupported verification scenario schema version",
		},
		{
			name: "トランザクション開始失敗",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioVersionRows(0),
				begin: func() (driver.Tx, error) {
					return nil, errors.New("begin failed")
				},
			},
			want: "begin verification scenario migration",
		},
		{
			name:   "テーブル作成失敗",
			script: verificationScenarioMigrationExecError("CREATE TABLE", "create failed"),
			want:   "create verification scenarios table",
		},
		{
			name:   "インデックス作成失敗",
			script: verificationScenarioMigrationExecError("CREATE INDEX", "index failed"),
			want:   "create verification scenario index",
		},
		{
			name:   "ワークスペーステーブル作成失敗",
			script: verificationScenarioMigrationExecError("CREATE TABLE verification_workspaces", "workspace table failed"),
			want:   "create verification workspaces table",
		},
		{
			name: "実行テーブル作成失敗",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioVersionRows(1),
				exec: func(query string) (driver.Result, error) {
					if containsErrorTextValue(query, "CREATE TABLE verification_runs") {
						return nil, errors.New("run table failed")
					}

					return driver.RowsAffected(1), nil
				},
			},
			want: "create verification runs table",
		},
		{
			name: "ワークスペース名追加失敗",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioVersionRows(2),
				exec: func(query string) (driver.Result, error) {
					if containsErrorTextValue(query, "ALTER TABLE verification_workspaces") {
						return nil, errors.New("alter failed")
					}

					return driver.RowsAffected(1), nil
				},
			},
			want: "add verification workspace name",
		},
		{
			name: "現在ワークスペーステーブル作成失敗",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioVersionRows(3),
				exec: func(query string) (driver.Result, error) {
					if containsErrorTextValue(query, "CREATE TABLE current_verification_workspaces") {
						return nil, errors.New("current workspace table failed")
					}

					return driver.RowsAffected(1), nil
				},
			},
			want: "create current verification workspaces table",
		},
		{
			name: "実行中runインデックス作成失敗",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioVersionRows(4),
				exec: func(query string) (driver.Result, error) {
					if containsErrorTextValue(query, "CREATE UNIQUE INDEX idx_verification_runs_active_per_scenario") {
						return nil, errors.New("active run index failed")
					}

					return driver.RowsAffected(1), nil
				},
			},
			want: "create active verification run index",
		},
		{
			name: "実行結果テーブル作成失敗",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioVersionRows(5),
				exec: func(query string) (driver.Result, error) {
					if containsErrorTextValue(query, "CREATE TABLE verification_run_measurements") {
						return nil, errors.New("run result table failed")
					}

					return driver.RowsAffected(1), nil
				},
			},
			want: "create verification run result table",
		},
		{
			name:   "ワークスペース通常化失敗",
			script: verificationScenarioMigrationExecError("UPDATE verification_workspaces", "normalize failed"),
			want:   "normalize verification workspace state",
		},
		{
			name:   "中断run取消失敗",
			script: verificationScenarioMigrationExecError("UPDATE verification_runs", "cancel failed"),
			want:   "cancel interrupted verification runs",
		},
		{
			name:   "現在ワークスペース削除失敗",
			script: verificationScenarioMigrationExecError("DELETE FROM current_verification_workspaces", "reset failed"),
			want:   "reset current verification workspaces",
		},
		{
			name:   "バージョン保存失敗",
			script: verificationScenarioMigrationExecError("PRAGMA user_version = 6", "version write failed"),
			want:   "write verification scenario schema version",
		},
		{
			name: "コミット失敗",
			script: verificationScenarioDatabaseScript{
				query: verificationScenarioVersionRows(0),
				begin: func() (driver.Tx, error) {
					return verificationScenarioTestTransaction{commitErr: errors.New("commit failed")}, nil
				},
			},
			want: "commit verification scenario migration",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database := openVerificationScenarioTestDatabase(t, tt.name, tt.script)
			defer database.Close()

			err := migrateVerificationScenarioDatabase(context.Background(), database)
			if tt.want == "" {
				if err != nil {
					t.Errorf("migrateVerificationScenarioDatabase() error = %v, want nil", err)
				}

				return
			}
			if !containsErrorText(err, tt.want) {
				t.Errorf("migrateVerificationScenarioDatabase() error = %v, want text %q", err, tt.want)
			}
		})
	}
}

// SQLiteシナリオDBパス検証
func TestNewSQLiteVerificationScenarioRepository(t *testing.T) {
	tests := []struct {
		name      string
		directory string
	}{
		{
			name:      "設定ディレクトリ配下へ配置する",
			directory: t.TempDir(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := NewSQLiteVerificationScenarioRepository(tt.directory)
			want := filepath.Join(tt.directory, verificationScenarioDatabaseName)
			if repository.databasePath != want {
				t.Errorf("database path = %q, want %q", repository.databasePath, want)
			}
		})
	}
}

type verificationScenarioSeed struct {
	id             string
	profileID      string
	name           string
	primaryTable   string
	definitionJSON string
	workspaceName  *string
	createdAt      string
	updatedAt      string
}

// 初期化済みシナリオリポジトリ生成
func newInitializedVerificationScenarioRepository(t *testing.T) *SQLiteVerificationScenarioRepository {
	t.Helper()
	repository := NewSQLiteVerificationScenarioRepository(t.TempDir())
	if err := repository.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}

	return repository
}

// シナリオDBシード
func seedVerificationScenario(t *testing.T, databasePath string, seed verificationScenarioSeed) {
	t.Helper()
	repository := &SQLiteVerificationScenarioRepository{databasePath: databasePath}
	if err := repository.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	database, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer database.Close()
	definitionJSON := seed.definitionJSON
	if definitionJSON == "" {
		definitionJSON = "{}"
	}
	createdAt := seed.createdAt
	if createdAt == "" {
		createdAt = seed.updatedAt
	}
	if _, err := database.ExecContext(context.Background(), `INSERT INTO scenarios (id, profile_id, name, primary_table, definition_json, workspace_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, seed.id, seed.profileID, seed.name, seed.primaryTable, definitionJSON, seed.workspaceName, createdAt, seed.updatedAt); err != nil {
		t.Fatalf("INSERT scenarios error = %v", err)
	}
}

// シナリオ時刻変換
func mustParseScenarioTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		t.Fatalf("time.Parse() error = %v", err)
	}

	return parsed
}

// テスト用DBオープン差替
func withVerificationScenarioOpener(t *testing.T, opener func(string, string) (*sql.DB, error)) {
	t.Helper()
	previous := openVerificationScenarioDatabase
	openVerificationScenarioDatabase = opener
	t.Cleanup(func() { openVerificationScenarioDatabase = previous })
}

// テスト用スクリプトオープン生成
func verificationScenarioScriptOpener(name string, script verificationScenarioDatabaseScript) func(string, string) (*sql.DB, error) {
	return func(string, string) (*sql.DB, error) {
		return openVerificationScenarioTestDatabase(nil, name, script), nil
	}
}

// テスト用DB生成
func openVerificationScenarioTestDatabase(t *testing.T, name string, script verificationScenarioDatabaseScript) *sql.DB {
	if t != nil {
		t.Helper()
	}
	verificationScenarioTestScriptsMu.Lock()
	verificationScenarioTestScripts[name] = script
	verificationScenarioTestScriptsMu.Unlock()
	database, err := sql.Open(verificationScenarioTestDriverName, name)
	if err != nil {
		if t != nil {
			t.Fatalf("sql.Open() error = %v", err)
		}

		panic(err)
	}

	return database
}

// バージョン行生成
func verificationScenarioVersionRows(version int64) func(string) (driver.Rows, error) {
	return func(string) (driver.Rows, error) {
		return &verificationScenarioTestRows{
			columns: []string{"user_version"},
			values:  [][]driver.Value{{version}},
		}, nil
	}
}

// EXISTS結果行生成
func verificationScenarioExistsRows(exists bool) *verificationScenarioTestRows {
	return &verificationScenarioTestRows{
		columns: []string{"exists"},
		values:  [][]driver.Value{{exists}},
	}
}

// 検証実行中状態行生成
func verificationScenarioFinishStateRows(string) (driver.Rows, error) {
	return &verificationScenarioTestRows{
		columns: []string{"state"},
		values:  [][]driver.Value{{"running"}},
	}, nil
}

// 検証実行状態と所有確認行生成
func verificationScenarioFinishStateAndExistsRows(query string) (driver.Rows, error) {
	if strings.HasPrefix(query, "SELECT state") {
		return verificationScenarioFinishStateRows(query)
	}

	return verificationScenarioExistsRows(true), nil
}

// 検証実行SQL失敗生成
func verificationScenarioFinishExecFailure(target, message string) func(string) (driver.Result, error) {
	return func(query string) (driver.Result, error) {
		if query == target || strings.HasPrefix(query, target) {
			return nil, errors.New(message)
		}

		return driver.RowsAffected(1), nil
	}
}

// 検証実行明細行生成
func verificationRunDetailRows(table string, values []driver.Value) *verificationScenarioTestRows {
	columns := []string{}
	switch table {
	case "verification_run_phase_counts":
		columns = []string{
			"phase",
			"completed",
			"total",
			"succeeded",
			"failed",
		}
	case "verification_run_measurements":
		columns = []string{
			"name",
			"elapsed_milliseconds",
			"row_count",
			"failed",
		}
	case "verification_run_observations":
		columns = []string{
			"kind",
			"message",
		}
	case "verification_run_plan_summaries":
		columns = []string{
			"operation",
			"node_type",
			"estimated_rows",
			"actual_rows",
			"uses_index",
		}
	}
	rows := &verificationScenarioTestRows{columns: columns}
	if values != nil {
		rows.values = [][]driver.Value{values}
	}

	return rows
}

// 検証実行明細クエリ行生成
func verificationRunDetailRowsForQuery(query string) *verificationScenarioTestRows {
	for _, table := range []string{
		"verification_run_phase_counts",
		"verification_run_measurements",
		"verification_run_observations",
		"verification_run_plan_summaries",
	} {
		if containsErrorTextValue(query, table) {
			return verificationRunDetailRows(table, nil)
		}
	}

	return &verificationScenarioTestRows{}
}

// 停止済み状態行生成
func verificationScenarioInactiveRows(query string) (driver.Rows, error) {
	if containsErrorTextValue(query, "verification_workspaces") {
		return verificationScenarioExistsRows(false), nil
	}

	return verificationScenarioExistsRows(false), nil
}

// テスト用クエリ障害
func verificationScenarioQueryFailure(string) (driver.Rows, error) {
	return nil, errors.New("query failed")
}

// テスト用実行障害
func verificationScenarioExecFailure(string) (driver.Result, error) {
	return nil, errors.New("exec failed")
}

// シナリオ行生成
func verificationScenarioRows(id, name, primaryTable, updatedAt string) *verificationScenarioTestRows {
	return &verificationScenarioTestRows{
		columns: []string{
			"id",
			"name",
			"primary_table",
			"updated_at",
		},
		values: [][]driver.Value{
			{
				id,
				name,
				primaryTable,
				updatedAt,
			},
		},
	}
}

// シナリオ詳細行生成
func verificationScenarioDetailRows(id, name, primaryTable, definitionJSON string, workspaceName *string, createdAt, updatedAt string) *verificationScenarioTestRows {
	var workspaceValue driver.Value
	if workspaceName != nil {
		workspaceValue = *workspaceName
	}

	return &verificationScenarioTestRows{
		columns: []string{
			"id",
			"name",
			"primary_table",
			"definition_json",
			"workspace_name",
			"created_at",
			"updated_at",
		},
		values: [][]driver.Value{
			{
				id,
				name,
				primaryTable,
				definitionJSON,
				workspaceValue,
				createdAt,
				updatedAt,
			},
		},
	}
}

// マイグレーションSQL障害生成
func verificationScenarioMigrationExecError(target, message string) verificationScenarioDatabaseScript {
	return verificationScenarioDatabaseScript{
		query: verificationScenarioVersionRows(0),
		exec: func(query string) (driver.Result, error) {
			if query == target || containsErrorText(errors.New(query), target) {
				return nil, errors.New(message)
			}

			return driver.RowsAffected(1), nil
		},
	}
}

// エラー文言包含判定
func containsErrorText(err error, want string) bool {
	return err != nil && want != "" && containsErrorTextValue(err.Error(), want)
}

// 文字列包含判定
func containsErrorTextValue(value, want string) bool {
	return len(want) <= len(value) && (value == want || containsSubstring(value, want))
}

// 部分文字列判定
func containsSubstring(value, want string) bool {
	for index := 0; index+len(want) <= len(value); index++ {
		if value[index:index+len(want)] == want {
			return true
		}
	}

	return false
}

type verificationWorkspaceCredentialsStub struct {
	password        string
	found           bool
	err             error
	credentialCalls *int
}

// 資格情報取得再現
func (s verificationWorkspaceCredentialsStub) GetCredential(string) (string, bool, error) {
	if s.credentialCalls != nil {
		*s.credentialCalls++
	}

	return s.password, s.found, s.err
}

// 外部検証先DDL検証
func TestVerificationWorkspaceRepositoryDDL(t *testing.T) {
	profile := verificationWorkspaceProfile(t, domain.DBTypeMySQL)
	tests := []struct {
		name                  string
		dbType                domain.DBType
		delete                bool
		workspaceName         string
		host                  string
		credentials           verificationWorkspaceCredentialsStub
		open                  func(string, string) (*sql.DB, error)
		context               context.Context
		wantStatement         string
		wantError             string
		wantOpenCalls         int
		wantCredentialSkipped bool
	}{
		{
			name:          "MySQL databaseを作成する",
			dbType:        domain.DBTypeMySQL,
			workspaceName: "db_checker_v_profile_scenario",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			wantStatement: "CREATE DATABASE `db_checker_v_profile_scenario`",
			wantOpenCalls: 1,
		},
		{
			name:          "PostgreSQL schemaを作成する",
			dbType:        domain.DBTypePostgres,
			workspaceName: "db_checker_v_profile_scenario",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			wantStatement: `CREATE SCHEMA "db_checker_v_profile_scenario"`,
			wantOpenCalls: 1,
		},
		{
			name:          "MySQL databaseを削除する",
			dbType:        domain.DBTypeMySQL,
			delete:        true,
			workspaceName: "db_checker_v_profile_scenario",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			wantStatement: "DROP DATABASE IF EXISTS `db_checker_v_profile_scenario`",
			wantOpenCalls: 1,
		},
		{
			name:          "PostgreSQL schemaを削除する",
			dbType:        domain.DBTypePostgres,
			delete:        true,
			workspaceName: "db_checker_v_profile_scenario",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			wantStatement: `DROP SCHEMA IF EXISTS "db_checker_v_profile_scenario" CASCADE`,
			wantOpenCalls: 1,
		},
		{
			name:          "IPv4 loopback hostでdatabaseを作成する",
			workspaceName: "db_checker_v_profile_scenario",
			host:          "127.0.0.1",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			wantStatement: "CREATE DATABASE `db_checker_v_profile_scenario`",
			wantOpenCalls: 1,
		},
		{
			name:          "IPv6 loopback hostでdatabaseを作成する",
			workspaceName: "db_checker_v_profile_scenario",
			host:          "::1",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			wantStatement: "CREATE DATABASE `db_checker_v_profile_scenario`",
			wantOpenCalls: 1,
		},
		{
			name:          "localhostを資格情報取得前に拒否する",
			workspaceName: "db_checker_v_profile_scenario",
			host:          "localhost",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			wantError:             "verification workspace host is not allowed",
			wantCredentialSkipped: true,
		},
		{
			name:          "localhostの削除を資格情報取得前に拒否する",
			delete:        true,
			workspaceName: "db_checker_v_profile_scenario",
			host:          "localhost",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			wantError:             "verification workspace host is not allowed",
			wantCredentialSkipped: true,
		},
		{
			name:          "リモートhostを資格情報取得前に拒否する",
			workspaceName: "db_checker_v_profile_scenario",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			wantError:             "verification workspace host is not allowed",
			wantCredentialSkipped: true,
		},
		{
			name:          "リモートhostの削除を資格情報取得前に拒否する",
			delete:        true,
			workspaceName: "db_checker_v_profile_scenario",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			wantError:             "verification workspace host is not allowed",
			wantCredentialSkipped: true,
		},
		{
			name:          "不正な識別子では接続しない",
			workspaceName: "invalid-name",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			wantError: "invalid verification workspace identifier",
		},
		{
			name:          "資格情報なしでは作成接続しない",
			workspaceName: "db_checker_v_profile_scenario",
			credentials: verificationWorkspaceCredentialsStub{
				found: false,
			},
			wantError: "verification credential unavailable",
		},
		{
			name:          "資格情報取得失敗を安全に返す",
			workspaceName: "db_checker_v_profile_scenario",
			credentials: verificationWorkspaceCredentialsStub{
				err: errors.New("password=secret"),
			},
			wantError: "load verification credential",
		},
		{
			name:          "接続失敗を安全に返す",
			workspaceName: "db_checker_v_profile_scenario",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			open: func(string, string) (*sql.DB, error) {
				return nil, errors.New("dsn=password=secret")
			},
			wantError:     "open verification connection",
			wantOpenCalls: 1,
		},
		{
			name:          "実行失敗を安全に返す",
			workspaceName: "db_checker_v_profile_scenario",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			open:          verificationWorkspaceScriptOpener("workspace-exec-error", errors.New("password=secret")),
			wantError:     "create verification workspace",
			wantOpenCalls: 1,
		},
		{
			name:          "削除時に不正な識別子では接続しない",
			delete:        true,
			workspaceName: "invalid-name",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			wantError: "invalid verification workspace identifier",
		},
		{
			name:          "削除時に資格情報なしでは接続しない",
			delete:        true,
			workspaceName: "db_checker_v_profile_scenario",
			credentials: verificationWorkspaceCredentialsStub{
				found: false,
			},
			wantError: "verification credential unavailable",
		},
		{
			name:          "削除時の資格情報取得失敗を安全に返す",
			delete:        true,
			workspaceName: "db_checker_v_profile_scenario",
			credentials: verificationWorkspaceCredentialsStub{
				err: errors.New("password=secret"),
			},
			wantError: "load verification credential",
		},
		{
			name:          "削除時の接続失敗を安全に返す",
			delete:        true,
			workspaceName: "db_checker_v_profile_scenario",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			open: func(string, string) (*sql.DB, error) {
				return nil, errors.New("dsn=password=secret")
			},
			wantError:     "open verification connection",
			wantOpenCalls: 1,
		},
		{
			name:          "削除時の実行失敗を安全に返す",
			delete:        true,
			workspaceName: "db_checker_v_profile_scenario",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			open:          verificationWorkspaceScriptOpener("workspace-drop-exec-error", errors.New("password=secret")),
			wantError:     "delete verification workspace",
			wantOpenCalls: 1,
		},
		{
			name:          "キャンセル済みcontextを安全に返す",
			workspaceName: "db_checker_v_profile_scenario",
			credentials: verificationWorkspaceCredentialsStub{
				password: "secret",
				found:    true,
			},
			context:       verificationWorkspaceCanceledContext(),
			wantError:     "create verification workspace",
			wantOpenCalls: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			statement := ""
			openCalls := 0
			credentialCalls := 0
			credentials := tt.credentials
			credentials.credentialCalls = &credentialCalls
			open := tt.open
			if open == nil {
				open = func(driverName, dsn string) (*sql.DB, error) {
					openCalls++
					if strings.Contains(dsn, "secret") == false {
						t.Errorf("DSN = %q, want credential", dsn)
					}

					return openVerificationScenarioTestDatabase(nil, "workspace-"+tt.name, verificationScenarioDatabaseScript{
						query: func(query string) (driver.Rows, error) {
							if strings.Contains(query, "information_schema.key_column_usage") {
								return verificationForeignKeyRows(), nil
							}
							if strings.Contains(query, "information_schema.schemata") {
								return &verificationScenarioTestRows{
									columns: []string{"exists"},
									values:  [][]driver.Value{{false}},
								}, nil
							}

							return &verificationScenarioTestRows{columns: []string{"name"}}, nil
						},
						exec: func(query string) (driver.Result, error) {
							statement = query

							return driver.RowsAffected(1), nil
						},
					}), nil
				}
			} else {
				baseOpen := open
				open = func(driverName, dsn string) (*sql.DB, error) {
					openCalls++

					return baseOpen(driverName, dsn)
				}
			}
			repository := &VerificationWorkspaceRepository{
				credentials: credentials,
				open:        open,
			}
			selected := profile
			if tt.dbType != "" {
				selected = verificationWorkspaceProfile(t, tt.dbType)
			}
			if tt.host != "" {
				selected.Host = tt.host
			} else if strings.Contains(tt.name, "リモートhost") {
				selected.Host = "db.example.com"
			}
			ctx := tt.context
			if ctx == nil {
				ctx = context.Background()
			}

			var err error
			if tt.delete {
				err = repository.DeleteWorkspace(ctx, selected, tt.workspaceName)
			} else {
				err = repository.CreateWorkspace(ctx, selected, tt.workspaceName)
			}
			if tt.wantError == "" && err != nil {
				t.Fatalf("workspace DDL error = %v", err)
			}
			if tt.wantError != "" && (err == nil || err.Error() != tt.wantError) {
				t.Errorf("workspace DDL error = %v, want %q", err, tt.wantError)
			}
			if err != nil && strings.Contains(err.Error(), "secret") {
				t.Errorf("workspace DDL error = %q, must not contain credential", err)
			}
			if openCalls != tt.wantOpenCalls {
				t.Errorf("open calls = %d, want %d", openCalls, tt.wantOpenCalls)
			}
			if tt.wantCredentialSkipped && credentialCalls != 0 {
				t.Errorf("credential calls = %d, want 0", credentialCalls)
			}
			if statement != tt.wantStatement {
				t.Errorf("statement = %q, want %q", statement, tt.wantStatement)
			}
		})
	}
}

// 検証先識別子と文字列引用検証
func TestQuoteVerificationValue(t *testing.T) {
	tests := []struct {
		name       string
		dbType     domain.DBType
		identifier string
		want       string
	}{
		{
			name:       "MySQL backtickをエスケープする",
			dbType:     domain.DBTypeMySQL,
			identifier: "order`detail",
			want:       "`order``detail`",
		},
		{
			name:       "PostgreSQL double quoteをエスケープする",
			dbType:     domain.DBTypePostgres,
			identifier: `order"detail`,
			want:       `"order""detail"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := quoteVerificationIdentifier(tt.dbType, tt.identifier); got != tt.want {
				t.Errorf("quoteVerificationIdentifier() = %q, want %q", got, tt.want)
			}
		})
	}
	if got := quoteVerificationString(`"workspace"."sequence'name"`); got != `"workspace"."sequence''name"` {
		t.Errorf("quoteVerificationString() = %q, want %q", got, `"workspace"."sequence''name"`)
	}
}

// 構造複製補償削除失敗からの再試行検証
func TestVerificationWorkspaceRepositoryCreateWorkspaceRecoversAfterCleanupFailure(t *testing.T) {
	profile := verificationWorkspaceProfile(t, domain.DBTypeMySQL)
	workspaceExists := false
	copyFailed := false
	cleanupFailed := false
	repository := &VerificationWorkspaceRepository{
		credentials: verificationWorkspaceCredentialsStub{
			password: "secret",
			found:    true,
		},
		open: func(string, string) (*sql.DB, error) {
			return openVerificationScenarioTestDatabase(t, "workspace-cleanup-retry", verificationScenarioDatabaseScript{
				query: func(query string) (driver.Rows, error) {
					if strings.Contains(query, "information_schema.key_column_usage") {
						return verificationForeignKeyRows(), nil
					}
					if strings.Contains(query, "information_schema.schemata") {
						return &verificationScenarioTestRows{
							columns: []string{"exists"},
							values:  [][]driver.Value{{workspaceExists}},
						}, nil
					}
					if workspaceExists && !copyFailed {
						return &verificationScenarioTestRows{
							columns: []string{"table_name"},
							values:  [][]driver.Value{{"source_table"}},
						}, nil
					}

					return &verificationScenarioTestRows{columns: []string{"table_name"}}, nil
				},
				exec: func(statement string) (driver.Result, error) {
					switch {
					case strings.HasPrefix(statement, "CREATE DATABASE"):
						workspaceExists = true
					case strings.HasPrefix(statement, "CREATE TABLE"):
						copyFailed = true

						return nil, errors.New("copy failed")
					case strings.HasPrefix(statement, "DROP DATABASE") && copyFailed && !cleanupFailed:
						cleanupFailed = true

						return nil, errors.New("cleanup failed")
					case strings.HasPrefix(statement, "DROP DATABASE"):
						workspaceExists = false
					}

					return driver.RowsAffected(1), nil
				},
			}), nil
		},
	}

	err := repository.CreateWorkspace(context.Background(), profile, "db_checker_v_profile_scenario")
	if got := fmt.Sprint(err); got != "cleanup verification workspace" {
		t.Errorf("CreateWorkspace() error = %q, want %q", got, "cleanup verification workspace")
	}
	if !workspaceExists {
		t.Error("workspace exists after cleanup failure = false, want true")
	}
	if err := repository.CreateWorkspace(context.Background(), profile, "db_checker_v_profile_scenario"); err != nil {
		t.Fatalf("CreateWorkspace() retry error = %v", err)
	}
	if !workspaceExists {
		t.Error("workspace exists after retry = false, want true")
	}
}

// 検証namespace存在確認検証
func TestVerificationNamespaceExists(t *testing.T) {
	tests := []struct {
		name      string
		dbType    domain.DBType
		queryErr  error
		exists    bool
		wantError bool
	}{
		{
			name:   "MySQL namespaceを取得する",
			dbType: domain.DBTypeMySQL,
			exists: true,
		},
		{
			name:   "PostgreSQL namespaceを取得する",
			dbType: domain.DBTypePostgres,
			exists: true,
		},
		{
			name:      "問い合わせ失敗を返す",
			dbType:    domain.DBTypeMySQL,
			queryErr:  errors.New("query failed"),
			wantError: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database := openVerificationScenarioTestDatabase(t, "workspace-exists-"+tt.name, verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					if tt.queryErr != nil {
						return nil, tt.queryErr
					}

					return &verificationScenarioTestRows{
						columns: []string{"exists"},
						values:  [][]driver.Value{{tt.exists}},
					}, nil
				},
			})
			defer database.Close()

			got, err := verificationNamespaceExists(context.Background(), database, tt.dbType, "db_checker_v_profile_scenario")
			if (err != nil) != tt.wantError {
				t.Fatalf("verificationNamespaceExists() error = %v, want error %v", err, tt.wantError)
			}
			if !tt.wantError && got != tt.exists {
				t.Errorf("verificationNamespaceExists() = %v, want %v", got, tt.exists)
			}
		})
	}
}

// 検証外部キー取得と外部namespace判定検証
func TestVerificationForeignKeys(t *testing.T) {
	tests := []struct {
		name         string
		dbType       domain.DBType
		sourceName   string
		rows         *verificationScenarioTestRows
		want         []verificationForeignKey
		wantExternal bool
		wantError    bool
	}{
		{
			name:       "MySQL同一databaseの外部キーを取得する",
			dbType:     domain.DBTypeMySQL,
			sourceName: "app",
			rows:       verificationForeignKeyTestRows("app"),
			want: []verificationForeignKey{
				{
					name:                "fk_child_parent",
					tableName:           "children",
					columns:             []string{"parent_id"},
					referencedNamespace: "app",
					referencedTable:     "parents",
					referencedColumn:    []string{"id"},
					updateRule:          "CASCADE",
					deleteRule:          "RESTRICT",
				},
			},
			wantExternal: false,
		},
		{
			name:       "PostgreSQL外部schemaの外部キーを取得する",
			dbType:     domain.DBTypePostgres,
			sourceName: "public",
			rows:       verificationForeignKeyTestRows("shared"),
			want: []verificationForeignKey{
				{
					name:                "fk_child_parent",
					tableName:           "children",
					columns:             []string{"parent_id"},
					referencedNamespace: "shared",
					referencedTable:     "parents",
					referencedColumn:    []string{"id"},
					updateRule:          "CASCADE",
					deleteRule:          "RESTRICT",
				},
			},
			wantExternal: true,
		},
		{
			name:       "外部キー行の読取失敗を返す",
			dbType:     domain.DBTypeMySQL,
			sourceName: "app",
			rows: &verificationScenarioTestRows{
				columns: verificationForeignKeyRows().columns,
				values: [][]driver.Value{
					{
						nil,
						"children",
						"parent_id",
						int64(1),
						"app",
						"parents",
						"id",
						"CASCADE",
						"RESTRICT",
					},
				},
			},
			wantExternal: false,
			wantError:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database := openVerificationScenarioTestDatabase(t, "workspace-foreign-keys-"+tt.name, verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					return tt.rows, nil
				},
			})
			defer database.Close()

			got, err := verificationForeignKeys(context.Background(), database, tt.dbType, tt.sourceName)
			if tt.wantError {
				if err == nil {
					t.Error("verificationForeignKeys() error = nil, want error")
				}

				return
			}
			if err != nil {
				t.Fatalf("verificationForeignKeys() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("verificationForeignKeys() = %#v, want %#v", got, tt.want)
			}
			if gotExternal := hasExternalVerificationForeignKey(got, tt.sourceName); gotExternal != tt.wantExternal {
				t.Errorf("hasExternalVerificationForeignKey() = %v, want %v", gotExternal, tt.wantExternal)
			}
		})
	}
}

// 検証構造複製補助関数の行読取・DDL失敗検証
func TestVerificationWorkspaceStructureHelpersFailures(t *testing.T) {
	tests := []struct {
		name   string
		run    func(*sql.DB) error
		script verificationScenarioDatabaseScript
	}{
		{
			name: "テーブル名行の読取失敗を返す",
			run: func(database *sql.DB) error {
				_, err := verificationTableNames(context.Background(), database, domain.DBTypeMySQL, "app")

				return err
			},
			script: verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					return &verificationScenarioTestRows{
						columns: []string{"table_name"},
						values: [][]driver.Value{
							{nil},
						},
					}, nil
				},
			},
		},
		{
			name: "外部キー追加失敗を返す",
			run: func(database *sql.DB) error {
				return addVerificationForeignKeys(context.Background(), database, domain.DBTypeMySQL, "workspace", []verificationForeignKey{
					{
						name:             "fk_child_parent",
						tableName:        "children",
						columns:          []string{"parent_id"},
						referencedTable:  "parents",
						referencedColumn: []string{"id"},
						updateRule:       "CASCADE",
						deleteRule:       "RESTRICT",
					},
				})
			},
			script: verificationScenarioDatabaseScript{
				exec: func(string) (driver.Result, error) {
					return nil, errors.New("add foreign key failed")
				},
			},
		},
		{
			name: "PostgreSQL sequence行の読取失敗を返す",
			run: func(database *sql.DB) error {
				_, err := postgresVerificationSequences(context.Background(), database, "public")

				return err
			},
			script: verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					return &verificationScenarioTestRows{
						columns: []string{
							"sequencename",
							"data_type",
							"start_value",
							"min_value",
							"max_value",
							"increment_by",
							"cycle",
							"cache_size",
						},
						values: [][]driver.Value{
							{
								nil,
								"bigint",
								"1",
								"1",
								"9223372036854775807",
								"1",
								false,
								"1",
							},
						},
					}, nil
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database := openVerificationScenarioTestDatabase(t, "workspace-structure-helper-"+tt.name, tt.script)
			defer database.Close()

			if err := tt.run(database); err == nil {
				t.Errorf("%s error = nil, want error", tt.name)
			}
		})
	}
}

// 外部namespace参照時のworkspace作成拒否検証
func TestVerificationWorkspaceRepositoryCreateWorkspaceRejectsExternalForeignKey(t *testing.T) {
	tests := []struct {
		name       string
		dbType     domain.DBType
		sourceName string
	}{
		{
			name:       "MySQL外部database参照を拒否する",
			dbType:     domain.DBTypeMySQL,
			sourceName: "external_database",
		},
		{
			name:       "PostgreSQL外部schema参照を拒否する",
			dbType:     domain.DBTypePostgres,
			sourceName: "external_schema",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			executed := false
			repository := &VerificationWorkspaceRepository{
				credentials: verificationWorkspaceCredentialsStub{
					password: "secret",
					found:    true,
				},
				open: func(string, string) (*sql.DB, error) {
					return openVerificationScenarioTestDatabase(t, "workspace-external-foreign-key-"+tt.name, verificationScenarioDatabaseScript{
						query: func(string) (driver.Rows, error) {
							return verificationForeignKeyTestRows(tt.sourceName), nil
						},
						exec: func(string) (driver.Result, error) {
							executed = true

							return driver.RowsAffected(1), nil
						},
					}), nil
				},
			}

			err := repository.CreateWorkspace(context.Background(), verificationWorkspaceProfile(t, tt.dbType), "db_checker_v_profile_scenario")
			if got := fmt.Sprint(err); got != "verification workspace has an external foreign key" {
				t.Errorf("CreateWorkspace() error = %q, want %q", got, "verification workspace has an external foreign key")
			}
			if executed {
				t.Error("workspace statement executed = true, want false")
			}
		})
	}
}

// 検証外部キー行生成
func verificationForeignKeyTestRows(referencedNamespace string) *verificationScenarioTestRows {
	return &verificationScenarioTestRows{
		columns: []string{
			"constraint_name",
			"table_name",
			"column_name",
			"ordinal_position",
			"referenced_namespace",
			"referenced_table_name",
			"referenced_column_name",
			"update_rule",
			"delete_rule",
		},
		values: [][]driver.Value{
			{
				"fk_child_parent",
				"children",
				"parent_id",
				int64(1),
				referencedNamespace,
				"parents",
				"id",
				"CASCADE",
				"RESTRICT",
			},
		},
	}
}

// 検証workspace作成の内部障害検証
func TestVerificationWorkspaceRepositoryCreateWorkspaceInternalFailures(t *testing.T) {
	tests := []struct {
		name      string
		query     func(string) (driver.Rows, error)
		exec      func(string) (driver.Result, error)
		wantError string
	}{
		{
			name: "外部キー取得失敗を返す",
			query: func(string) (driver.Rows, error) {
				return nil, errors.New("foreign key query failed")
			},
			wantError: "inspect verification workspace foreign keys",
		},
		{
			name: "workspace存在確認失敗を返す",
			query: func(query string) (driver.Rows, error) {
				if strings.Contains(query, "information_schema.key_column_usage") {
					return verificationForeignKeyRows(), nil
				}

				return nil, errors.New("namespace query failed")
			},
			wantError: "recover verification workspace",
		},
		{
			name: "既存workspace削除失敗を返す",
			query: func(query string) (driver.Rows, error) {
				if strings.Contains(query, "information_schema.key_column_usage") {
					return verificationForeignKeyRows(), nil
				}

				return verificationScenarioExistsRows(true), nil
			},
			exec: func(string) (driver.Result, error) {
				return nil, errors.New("delete failed")
			},
			wantError: "recover verification workspace",
		},
		{
			name: "構造複製失敗後に補償削除する",
			query: func(query string) (driver.Rows, error) {
				switch {
				case strings.Contains(query, "information_schema.key_column_usage"):
					return verificationForeignKeyRows(), nil
				case strings.Contains(query, "information_schema.schemata"):
					return verificationScenarioExistsRows(false), nil
				default:
					return nil, errors.New("table query failed")
				}
			},
			exec: func(string) (driver.Result, error) {
				return driver.RowsAffected(1), nil
			},
			wantError: "copy verification workspace structure",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := &VerificationWorkspaceRepository{
				credentials: verificationWorkspaceCredentialsStub{
					password: "secret",
					found:    true,
				},
				open: func(string, string) (*sql.DB, error) {
					return openVerificationScenarioTestDatabase(t, "workspace-internal-failure-"+tt.name, verificationScenarioDatabaseScript{
						query: tt.query,
						exec:  tt.exec,
					}), nil
				},
			}

			err := repository.CreateWorkspace(context.Background(), verificationWorkspaceProfile(t, domain.DBTypeMySQL), "db_checker_v_profile_scenario")
			if got := fmt.Sprint(err); got != tt.wantError {
				t.Errorf("CreateWorkspace() error = %q, want %q", got, tt.wantError)
			}
		})
	}
}

// 検証構造複製検証
func TestCopyVerificationStructure(t *testing.T) {
	tests := []struct {
		name        string
		profile     domain.Profile
		query       func(string) (driver.Rows, error)
		exec        func(string) (driver.Result, error)
		foreignKeys []verificationForeignKey
		wantError   bool
	}{
		{
			name:    "MySQLテーブル取得失敗を返す",
			profile: verificationWorkspaceProfile(t, domain.DBTypeMySQL),
			query: func(string) (driver.Rows, error) {
				return nil, errors.New("table query failed")
			},
			wantError: true,
		},
		{
			name:    "PostgreSQLのテーブルとsequenceを複製する",
			profile: verificationWorkspaceProfile(t, domain.DBTypePostgres),
			query:   verificationPostgresCopyRows,
			foreignKeys: []verificationForeignKey{
				{
					name:             "fk_children_parents",
					tableName:        "children",
					columns:          []string{"parent_id"},
					referencedTable:  "parents",
					referencedColumn: []string{"id"},
					updateRule:       "CASCADE",
					deleteRule:       "RESTRICT",
				},
			},
		},
		{
			name:    "PostgreSQLテーブル作成失敗を返す",
			profile: verificationWorkspaceProfile(t, domain.DBTypePostgres),
			query:   verificationPostgresCopyRows,
			exec: func(string) (driver.Result, error) {
				return nil, errors.New("create table failed")
			},
			wantError: true,
		},
		{
			name:    "PostgreSQLテーブル取得失敗を返す",
			profile: verificationWorkspaceProfile(t, domain.DBTypePostgres),
			query: func(string) (driver.Rows, error) {
				return nil, errors.New("table query failed")
			},
			wantError: true,
		},
		{
			name:    "PostgreSQLsequence取得失敗を返す",
			profile: verificationWorkspaceProfile(t, domain.DBTypePostgres),
			query: func(query string) (driver.Rows, error) {
				if strings.Contains(query, "pg_sequences") {
					return nil, errors.New("sequence query failed")
				}

				return verificationPostgresCopyRows(query)
			},
			wantError: true,
		},
		{
			name:    "PostgreSQLsequence作成失敗を返す",
			profile: verificationWorkspaceProfile(t, domain.DBTypePostgres),
			query:   verificationPostgresCopyRows,
			exec: func(statement string) (driver.Result, error) {
				if strings.HasPrefix(statement, "CREATE SEQUENCE") {
					return nil, errors.New("sequence create failed")
				}

				return driver.RowsAffected(1), nil
			},
			wantError: true,
		},
		{
			name:    "PostgreSQLsequence既定値取得失敗を返す",
			profile: verificationWorkspaceProfile(t, domain.DBTypePostgres),
			query: func(query string) (driver.Rows, error) {
				if strings.Contains(query, "pg_attrdef") {
					return nil, errors.New("sequence default query failed")
				}

				return verificationPostgresCopyRows(query)
			},
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database := openVerificationScenarioTestDatabase(t, "copy-verification-structure-"+tt.name, verificationScenarioDatabaseScript{
				query: tt.query,
				exec:  tt.exec,
			})
			defer database.Close()

			err := copyVerificationStructure(context.Background(), database, tt.profile, "workspace", tt.foreignKeys)
			if (err != nil) != tt.wantError {
				t.Errorf("copyVerificationStructure() error = %v, want error %v", err, tt.wantError)
			}
		})
	}
}

// PostgreSQL構造複製用行生成
func verificationPostgresCopyRows(query string) (driver.Rows, error) {
	switch {
	case strings.Contains(query, "information_schema.tables"):
		return &verificationScenarioTestRows{
			columns: []string{"table_name"},
			values: [][]driver.Value{
				{"parents"},
			},
		}, nil
	case strings.Contains(query, "pg_sequences"):
		return &verificationScenarioTestRows{
			columns: []string{
				"sequencename",
				"data_type",
				"start_value",
				"min_value",
				"max_value",
				"increment_by",
				"cycle",
				"cache_size",
			},
			values: [][]driver.Value{
				{
					"parent_sequence",
					"bigint",
					"1",
					"1",
					"9223372036854775807",
					"1",
					true,
					"1",
				},
				{
					"child_sequence",
					"bigint",
					"1",
					"1",
					"9223372036854775807",
					"1",
					false,
					"1",
				},
			},
		}, nil
	case strings.Contains(query, "pg_attrdef"):
		return &verificationScenarioTestRows{
			columns: []string{
				"table_name",
				"column_name",
				"sequence_name",
			},
			values: [][]driver.Value{
				{
					"parents",
					"id",
					"parent_sequence",
				},
			},
		}, nil
	default:
		return nil, errors.New("unexpected query")
	}
}

// PostgreSQL sequence既定値取得検証
func TestPostgresVerificationSequenceDefaults(t *testing.T) {
	tests := []struct {
		name      string
		rows      *verificationScenarioTestRows
		queryErr  error
		want      []postgresVerificationSequenceDefault
		wantError bool
	}{
		{
			name: "sequence既定値を取得する",
			rows: &verificationScenarioTestRows{
				columns: []string{
					"table_name",
					"column_name",
					"sequence_name",
				},
				values: [][]driver.Value{
					{
						"orders",
						"id",
						"orders_id_seq",
					},
				},
			},
			want: []postgresVerificationSequenceDefault{
				{
					tableName:    "orders",
					columnName:   "id",
					sequenceName: "orders_id_seq",
				},
			},
		},
		{
			name:      "問い合わせ失敗を返す",
			queryErr:  errors.New("query failed"),
			wantError: true,
		},
		{
			name: "走査失敗を返す",
			rows: &verificationScenarioTestRows{
				columns: []string{
					"table_name",
					"column_name",
					"sequence_name",
				},
				values: [][]driver.Value{
					{
						nil,
						"id",
						"orders_id_seq",
					},
				},
			},
			wantError: true,
		},
		{
			name: "行取得後の失敗を返す",
			rows: &verificationScenarioTestRows{
				columns: []string{
					"table_name",
					"column_name",
					"sequence_name",
				},
				nextErr: errors.New("row failed"),
			},
			wantError: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database := openVerificationScenarioTestDatabase(t, "workspace-sequence-defaults-"+tt.name, verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					return tt.rows, tt.queryErr
				},
			})
			defer database.Close()

			got, err := postgresVerificationSequenceDefaults(context.Background(), database, "public")
			if (err != nil) != tt.wantError {
				t.Fatalf("postgresVerificationSequenceDefaults() error = %v, want error %v", err, tt.wantError)
			}
			if !tt.wantError && !reflect.DeepEqual(got, tt.want) {
				t.Errorf("postgresVerificationSequenceDefaults() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

// PostgreSQL sequence既定値複製検証
func TestCopyPostgresSequenceDefaults(t *testing.T) {
	tests := []struct {
		name          string
		queryErr      error
		execErr       error
		wantStatement string
		wantError     bool
	}{
		{
			name:          "workspaceのsequenceを既定値へ設定する",
			wantStatement: `ALTER TABLE "workspace"."order""table" ALTER COLUMN "id" SET DEFAULT nextval('"workspace"."sequence''name"'::regclass)`,
		},
		{
			name:      "問い合わせ失敗を返す",
			queryErr:  errors.New("query failed"),
			wantError: true,
		},
		{
			name:      "設定失敗を返す",
			execErr:   errors.New("exec failed"),
			wantError: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			statement := ""
			database := openVerificationScenarioTestDatabase(t, "workspace-copy-defaults-"+tt.name, verificationScenarioDatabaseScript{
				query: func(string) (driver.Rows, error) {
					if tt.queryErr != nil {
						return nil, tt.queryErr
					}

					return &verificationScenarioTestRows{
						columns: []string{
							"table_name",
							"column_name",
							"sequence_name",
						},
						values: [][]driver.Value{
							{
								`order"table`,
								"id",
								"sequence'name",
							},
						},
					}, nil
				},
				exec: func(query string) (driver.Result, error) {
					statement = query

					if tt.execErr != nil {
						return nil, tt.execErr
					}

					return driver.RowsAffected(1), nil
				},
			})
			defer database.Close()

			err := copyPostgresSequenceDefaults(context.Background(), database, "public", "workspace")
			if (err != nil) != tt.wantError {
				t.Fatalf("copyPostgresSequenceDefaults() error = %v, want error %v", err, tt.wantError)
			}
			if tt.wantStatement != "" && statement != tt.wantStatement {
				t.Errorf("copyPostgresSequenceDefaults() statement = %q, want %q", statement, tt.wantStatement)
			}
		})
	}
}

// 検証先プロファイル生成
func verificationWorkspaceProfile(t *testing.T, dbType domain.DBType) domain.Profile {
	t.Helper()
	schema := "public"
	if dbType == domain.DBTypeMySQL {
		schema = ""
	}
	profile, err := domain.NewProfile("profile-1", "検証", dbType, "127.0.0.1", 3306, "app", schema, "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}

	return profile
}

// 実行失敗用オープン生成
func verificationWorkspaceScriptOpener(name string, execErr error) func(string, string) (*sql.DB, error) {
	return func(string, string) (*sql.DB, error) {
		return openVerificationScenarioTestDatabase(nil, name, verificationScenarioDatabaseScript{
			query: func(query string) (driver.Rows, error) {
				if strings.Contains(query, "information_schema.key_column_usage") {
					return verificationForeignKeyRows(), nil
				}

				return &verificationScenarioTestRows{
					columns: []string{"exists"},
					values:  [][]driver.Value{{false}},
				}, nil
			},
			exec: func(string) (driver.Result, error) { return nil, execErr },
		}), nil
	}
}

// 検証外部キー空行生成
func verificationForeignKeyRows() *verificationScenarioTestRows {
	return &verificationScenarioTestRows{
		columns: []string{
			"constraint_name",
			"table_name",
			"column_name",
			"ordinal_position",
			"referenced_table_schema",
			"referenced_table_name",
			"referenced_column_name",
			"update_rule",
			"delete_rule",
		},
	}
}

// キャンセル済みコンテキスト生成
func verificationWorkspaceCanceledContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	return ctx
}
