package usecase

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/yukihito-jokyu/DB-checker/internal/domain"
	apperr "github.com/yukihito-jokyu/DB-checker/internal/errors"
	"github.com/yukihito-jokyu/DB-checker/internal/repository"
)

type verificationScenarioProfilesStub struct {
	profiles        []domain.Profile
	activeID        *string
	err             error
	credential      string
	credentialFound bool
	credentialErr   error
	schema          domain.Schema
	schemaErr       error
}

// 検証投入SQL生成確認
func TestVerificationRunInsertStatement(t *testing.T) {
	tests := []struct {
		name        string
		dbType      domain.DBType
		table       domain.VerificationRunPlanTable
		row         int
		tables      []domain.VerificationRunPlanTable
		foreignKeys []domain.ForeignKey
		want        string
		wantErr     bool
	}{
		{
			name:   "既定値と生成列をDBへ委譲する",
			dbType: domain.DBTypePostgres,
			table: domain.VerificationRunPlanTable{
				Name:     "children",
				RowCount: 3,
				Columns: []domain.Column{
					{
						Name:         "id",
						DataType:     "integer",
						IsPrimaryKey: true,
					},
					{
						Name:         "parent_id",
						DataType:     "integer",
						IsForeignKey: true,
					},
					{
						Name:     "label",
						DataType: "text",
					},
					{
						Name:         "created_at",
						DataType:     "timestamp",
						DefaultValue: stringPointer("now()"),
					},
					{
						Name:        "computed",
						DataType:    "integer",
						IsGenerated: true,
					},
				},
			},
			row: 4,
			tables: []domain.VerificationRunPlanTable{
				{
					Name:     "parents",
					RowCount: 2,
					Columns: []domain.Column{
						{
							Name:         "id",
							DataType:     "integer",
							IsPrimaryKey: true,
						},
					},
				},
				{
					Name:     "children",
					RowCount: 3,
				},
			},
			foreignKeys: []domain.ForeignKey{{
				FromTable:   "children",
				FromColumns: []string{"parent_id"},
				ToTable:     "parents",
				ToColumns:   []string{"id"},
			}},
			want: "INSERT INTO \"children\" (\"id\", \"parent_id\", \"label\") VALUES (4, 2, 'v4')",
		},
		{
			name:   "対象列がないとき既定値だけで投入する",
			dbType: domain.DBTypeMySQL,
			table: domain.VerificationRunPlanTable{
				Name: "logs",
				Columns: []domain.Column{
					{
						Name:         "id",
						DataType:     "bigint",
						DefaultValue: stringPointer("auto"),
					},
				},
			},
			row:  1,
			want: "INSERT INTO `logs` () VALUES ()",
		},
		{
			name:   "PostgreSQLで対象列がないとき既定値だけで投入する",
			dbType: domain.DBTypePostgres,
			table: domain.VerificationRunPlanTable{
				Name: "logs",
				Columns: []domain.Column{{
					Name:         "id",
					DataType:     "bigint",
					DefaultValue: stringPointer("generated"),
				}},
			},
			row:  1,
			want: "INSERT INTO \"logs\" DEFAULT VALUES",
		},
		{
			name:   "存在しない親行は拒否する",
			dbType: domain.DBTypeMySQL,
			table: domain.VerificationRunPlanTable{
				Name: "children",
				Columns: []domain.Column{
					{
						Name:     "parent_id",
						DataType: "integer",
					},
				},
			},
			row: 1,
			tables: []domain.VerificationRunPlanTable{
				{
					Name:     "children",
					RowCount: 1,
				},
			},
			foreignKeys: []domain.ForeignKey{{
				FromTable:   "children",
				FromColumns: []string{"parent_id"},
				ToTable:     "parents",
				ToColumns:   []string{"id"},
			}},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := verificationRunInsertStatement(tt.dbType, tt.table, tt.row, tt.tables, tt.foreignKeys)
			if gotErr := err != nil; gotErr != tt.wantErr {
				t.Fatalf("verificationRunInsertStatement() error = %v, want error %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if got != tt.want {
				t.Errorf("verificationRunInsertStatement() = %q, want %q", got, tt.want)
			}
		})
	}
}

// 検証実行計画要約変換確認
func TestVerificationRunPlanSummaries(t *testing.T) {
	estimatedRows := 12.8
	actualRows := 4.2
	indexName := "orders_pkey"
	wantEstimatedRows := 12
	wantActualRows := 4
	tests := []struct {
		name  string
		nodes []domain.ExecutionPlanNode
		want  []domain.VerificationRunPlanSummary
	}{
		{
			name: "親子ノードを結果保存形式へ変換する",
			nodes: []domain.ExecutionPlanNode{{
				NodeType:      "Index Scan",
				IndexName:     &indexName,
				EstimatedRows: &estimatedRows,
				Children: []domain.ExecutionPlanNode{{
					NodeType:   "Seq Scan",
					ActualRows: &actualRows,
				}},
			}},
			want: []domain.VerificationRunPlanSummary{
				{
					Operation:     "SELECT * FROM orders",
					NodeType:      "Index Scan",
					EstimatedRows: &wantEstimatedRows,
					UsesIndex:     true,
				},
				{
					Operation:  "SELECT * FROM orders",
					NodeType:   "Seq Scan",
					ActualRows: &wantActualRows,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := verificationRunPlanSummaries("SELECT * FROM orders", tt.nodes)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("verificationRunPlanSummaries() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

// 検証実行終端処理確認
func TestVerificationScenarioUseCaseFinishVerificationRun(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	tests := []struct {
		name          string
		runState      string
		cause         error
		requested     string
		wantState     string
		wantErrorCode apperr.Code
	}{
		{
			name:          "準備失敗を失敗結果として保存する",
			runState:      "prepared",
			cause:         errors.New("inspect schema failed"),
			requested:     "failed",
			wantState:     "failed",
			wantErrorCode: apperr.CodeVerificationRunFailed,
		},
		{
			name:      "準備中の中断をキャンセル結果として保存する",
			runState:  "canceling",
			cause:     context.Canceled,
			requested: "failed",
			wantState: "canceled",
		},
		{
			name:      "タイムアウトをキャンセル結果として保存する",
			runState:  "prepared",
			cause:     context.DeadlineExceeded,
			requested: "failed",
			wantState: "canceled",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := &verificationScenarioRepositoryStub{
				runState:       tt.runState,
				runFound:       true,
				updateRunFound: true,
				saveRunFound:   true,
			}
			profiles := verificationScenarioProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			}
			useCase := NewVerificationScenarioUseCase(profiles, repository)

			got, gotErr := useCase.finishVerificationRun(context.Background(), newVerificationRun("scenario-1", "run-1"), tt.requested, func(domain.VerificationRunPhaseCount) {}, 0, 1, tt.cause)
			if tt.wantErrorCode != "" && !apperr.IsCode(gotErr, tt.wantErrorCode) {
				t.Errorf("finishVerificationRun() error = %v, want code %q", gotErr, tt.wantErrorCode)
			}
			if tt.wantErrorCode == "" && gotErr != nil {
				t.Errorf("finishVerificationRun() error = %v, want nil", gotErr)
			}
			if got.State != tt.wantState {
				t.Errorf("State = %q, want %q", got.State, tt.wantState)
			}
			if repository.savedRun.State != tt.wantState {
				t.Errorf("saved State = %q, want %q", repository.savedRun.State, tt.wantState)
			}
		})
	}
}

// 検証シナリオ実行確認
func TestVerificationScenarioUseCaseRunVerificationScenario(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	draft := newVerificationScenarioDraft(t)
	scenario, err := draft.NewVerificationScenario("scenario-1", time.Now())
	if err != nil {
		t.Fatalf("NewVerificationScenario() error = %v", err)
	}
	schema := domain.Schema{
		Tables: []domain.Table{
			{
				Namespace: "app",
				Name:      "orders",
				Columns: []domain.Column{
					{
						Name:         "id",
						DataType:     "bigint",
						IsPrimaryKey: true,
					},
				},
			},
			{
				Namespace: "app",
				Name:      "order_items",
				Columns: []domain.Column{
					{
						Name:         "id",
						DataType:     "bigint",
						IsPrimaryKey: true,
					},
				},
			},
		},
		ForeignKeys: []domain.ForeignKey{
			{
				FromTable:   "order_items",
				FromColumns: []string{"order_id"},
				ToTable:     "orders",
				ToColumns:   []string{"id"},
			},
		},
	}
	if _, err := domain.NewVerificationRunPlan(scenario, schema); err != nil {
		t.Fatalf("NewVerificationRunPlan() error = %v", err)
	}
	repository := &verificationScenarioRepositoryStub{
		scenario:       scenario,
		found:          true,
		workspaceState: "test",
		workspaceName:  "verification",
		workspaceFound: true,
		runState:       "prepared",
		runFound:       true,
		updateRunFound: true,
		saveRunFound:   true,
	}
	execution := &verificationRunExecutionStub{
		credential:      "secret",
		credentialFound: true,
		schema:          schema,
	}
	useCase := NewVerificationScenarioUseCaseWithExecution(
		verificationScenarioProfilesStub{
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
		},
		repository,
		nil,
		execution,
	)
	var progress []domain.VerificationRunPhaseCount
	got, runErr := useCase.RunVerificationScenario(context.Background(), scenario.ID, "run-1", func(count domain.VerificationRunPhaseCount) {
		progress = append(progress, count)
	})
	if runErr != nil {
		t.Fatalf("RunVerificationScenario() error = %v, saved run = %#v", runErr, repository.savedRun)
	}
	if got.State != "succeeded" {
		t.Errorf("State = %q, want %q", got.State, "succeeded")
	}
	if gotMeasurements := len(got.Measurements); gotMeasurements != 1 {
		t.Errorf("measurement count = %d, want 1", gotMeasurements)
	}
	if gotPlans := len(got.PlanSummaries); gotPlans != 1 {
		t.Errorf("plan summary count = %d, want 1", gotPlans)
	}
	if gotProgress := len(progress); gotProgress != 34 {
		t.Errorf("progress count = %d, want 34", gotProgress)
	}
	if gotStatements := len(execution.statements); gotStatements != 33 {
		t.Errorf("executed statement count = %d, want 33", gotStatements)
	}
	if !useCase.CanRunVerificationScenario() {
		t.Error("CanRunVerificationScenario() = false, want true")
	}
}

// 検証シナリオ実行失敗分岐確認
func TestVerificationScenarioUseCaseRunVerificationScenarioFailures(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	scenario, err := newVerificationScenarioDraft(t).NewVerificationScenario("scenario-1", time.Now())
	if err != nil {
		t.Fatalf("NewVerificationScenario() error = %v", err)
	}
	schema := domain.Schema{
		Tables: []domain.Table{
			{
				Namespace: "app",
				Name:      "orders",
				Columns: []domain.Column{
					{
						Name:         "id",
						DataType:     "bigint",
						IsPrimaryKey: true,
					},
				},
			},
			{
				Namespace: "app",
				Name:      "order_items",
				Columns: []domain.Column{
					{
						Name:         "id",
						DataType:     "bigint",
						IsPrimaryKey: true,
					},
				},
			},
		},
		ForeignKeys: []domain.ForeignKey{
			{
				FromTable:   "order_items",
				FromColumns: []string{"order_id"},
				ToTable:     "orders",
				ToColumns:   []string{"id"},
			},
		},
	}
	tests := []struct {
		name       string
		profiles   verificationScenarioProfilesStub
		repository verificationScenarioRepositoryStub
		execution  *verificationRunExecutionStub
		ctx        context.Context
		wantCode   apperr.Code
	}{
		{
			name:      "実行先未注入",
			execution: nil,
			wantCode:  apperr.CodeVerificationRunFailed,
		},
		{
			name: "プロファイル読込失敗",
			profiles: verificationScenarioProfilesStub{
				err: errors.New("load"),
			},
			execution: &verificationRunExecutionStub{},
		},
		{
			name: "アクティブプロファイルなし",
			profiles: verificationScenarioProfilesStub{
				profiles: []domain.Profile{
					profile,
				},
			},
			execution: &verificationRunExecutionStub{},
		},
		{
			name:      "ワークスペースなし",
			execution: &verificationRunExecutionStub{},
		},
		{
			name:      "資格情報なし",
			execution: &verificationRunExecutionStub{},
			wantCode:  apperr.CodeVerificationRunFailed,
		},
		{
			name: "スキーマ取得失敗",
			execution: &verificationRunExecutionStub{
				credential:      "secret",
				credentialFound: true,
				inspectErr:      errors.New("inspect"),
			},
			wantCode: apperr.CodeVerificationRunFailed,
		},
		{
			name: "削除SQL失敗",
			execution: &verificationRunExecutionStub{
				credential:      "secret",
				credentialFound: true,
				schema:          schema,
				executeErr:      errors.New("delete"),
				executeErrAt:    1,
			},
			wantCode: apperr.CodeVerificationRunFailed,
		},
		{
			name: "計画取得失敗",
			execution: &verificationRunExecutionStub{
				credential:      "secret",
				credentialFound: true,
				schema:          schema,
				explainErr:      errors.New("explain"),
			},
			wantCode: apperr.CodeVerificationRunFailed,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profiles := tt.profiles
			if profiles.profiles == nil && profiles.err == nil {
				profiles = verificationScenarioProfilesStub{
					profiles: []domain.Profile{
						profile,
					},
					activeID: stringPointer(profile.ID),
				}
			}
			repository := tt.repository
			if repository.workspaceState == "" && tt.name != "ワークスペースなし" {
				repository = verificationScenarioRepositoryStub{
					scenario:       scenario,
					found:          true,
					workspaceState: "test",
					workspaceName:  "verification",
					workspaceFound: true,
					runState:       "prepared",
					runFound:       true,
					updateRunFound: true,
					saveRunFound:   true,
				}
			}
			var useCase *VerificationScenarioUseCase
			if tt.execution == nil {
				useCase = NewVerificationScenarioUseCase(profiles, &repository)
			} else {
				useCase = NewVerificationScenarioUseCaseWithExecution(profiles, &repository, nil, tt.execution)
			}
			ctx := tt.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			_, gotErr := useCase.RunVerificationScenario(ctx, scenario.ID, "run-1", func(domain.VerificationRunPhaseCount) {})
			if gotErr == nil {
				t.Fatal("RunVerificationScenario() error = nil, want error")
			}
			if tt.wantCode != "" && !apperr.IsCode(gotErr, tt.wantCode) {
				t.Errorf("RunVerificationScenario() error = %v, want code %q", gotErr, tt.wantCode)
			}
		})
	}
}

// 検証シナリオ実行残存分岐確認
func TestVerificationScenarioUseCaseRunVerificationScenarioRemainingBranches(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	scenario, err := newVerificationScenarioDraft(t).NewVerificationScenario("scenario-1", time.Now())
	if err != nil {
		t.Fatalf("NewVerificationScenario() error = %v", err)
	}
	schema := runnableVerificationRunSchema()
	tests := []struct {
		name       string
		profiles   verificationScenarioProfilesStub
		repository VerificationScenarioRepository
		execution  *verificationRunExecutionStub
		ctx        context.Context
		wantNil    bool
	}{
		{
			name: "アクティブプロファイルが一覧にない",
			profiles: verificationScenarioProfilesStub{
				profiles: []domain.Profile{},
				activeID: stringPointer(profile.ID),
			},
			repository: runnableVerificationRunRepository(scenario),
			execution:  runnableVerificationRunExecution(schema),
		},
		{
			name: "状態リポジトリ未対応",
			profiles: verificationScenarioProfilesStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID: stringPointer(profile.ID),
			},
			repository: verificationScenarioRepositoryWithoutWorkspaceState{},
			execution:  runnableVerificationRunExecution(schema),
		},
		{
			name: "シナリオ未検出",
			profiles: verificationScenarioProfilesStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID: stringPointer(profile.ID),
			},
			repository: &verificationScenarioRepositoryStub{
				workspaceState: "test",
				workspaceName:  "verification",
				workspaceFound: true,
				saveRunFound:   true,
			},
			execution: runnableVerificationRunExecution(schema),
		},
		{
			name:       "スキーマ取得中に中断する",
			profiles:   runnableVerificationRunProfiles(profile),
			repository: runnableVerificationRunRepository(scenario),
			execution: func() *verificationRunExecutionStub {
				ctx, cancel := context.WithCancel(context.Background())
				execution := runnableVerificationRunExecution(schema)
				execution.inspectErr = errors.New("inspect")
				execution.inspectHook = cancel
				_ = ctx

				return execution
			}(),
			ctx:     canceledContext(),
			wantNil: true,
		},
		{
			name:       "実行計画生成失敗",
			profiles:   runnableVerificationRunProfiles(profile),
			repository: runnableVerificationRunRepository(scenario),
			execution:  runnableVerificationRunExecution(domain.Schema{}),
		},
		{
			name:       "状態更新失敗",
			profiles:   runnableVerificationRunProfiles(profile),
			repository: runnableVerificationRunRepositoryWithUpdateError(scenario),
			execution:  runnableVerificationRunExecution(schema),
		},
		{
			name:       "削除前に中断する",
			profiles:   runnableVerificationRunProfiles(profile),
			repository: runnableVerificationRunRepositoryWithCancel(scenario),
			execution:  runnableVerificationRunExecution(schema),
			ctx:        canceledContext(),
			wantNil:    true,
		},
		{
			name:       "投入SQL生成失敗",
			profiles:   runnableVerificationRunProfiles(profile),
			repository: runnableVerificationRunRepository(scenario),
			execution:  runnableVerificationRunExecution(invalidInsertVerificationRunSchema()),
		},
		{
			name:       "投入SQL実行失敗",
			profiles:   runnableVerificationRunProfiles(profile),
			repository: runnableVerificationRunRepository(scenario),
			execution: func() *verificationRunExecutionStub {
				execution := runnableVerificationRunExecution(schema)
				execution.executeErr = errors.New("insert")
				execution.executeErrAt = 2

				return execution
			}(),
		},
		{
			name:       "計測SQL実行失敗",
			profiles:   runnableVerificationRunProfiles(profile),
			repository: runnableVerificationRunRepository(scenario),
			execution: func() *verificationRunExecutionStub {
				execution := runnableVerificationRunExecution(schema)
				execution.executeErr = errors.New("measure")
				execution.executeErrAt = 32

				return execution
			}(),
		},
		{
			name:       "実行計画正規化失敗",
			profiles:   runnableVerificationRunProfiles(profile),
			repository: runnableVerificationRunRepository(scenario),
			execution: func() *verificationRunExecutionStub {
				execution := runnableVerificationRunExecution(schema)
				execution.rawPlan = "invalid"

				return execution
			}(),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := tt.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			useCase := NewVerificationScenarioUseCaseWithExecution(tt.profiles, tt.repository, nil, tt.execution)
			_, gotErr := useCase.RunVerificationScenario(ctx, scenario.ID, "run-1", func(domain.VerificationRunPhaseCount) {})
			if gotErr == nil && !tt.wantNil {
				t.Fatal("RunVerificationScenario() error = nil, want error")
			}
			if gotErr != nil && tt.wantNil {
				t.Errorf("RunVerificationScenario() error = %v, want nil", gotErr)
			}
		})
	}
}

// 検証シナリオ実行中断分岐確認
func TestVerificationScenarioUseCaseRunVerificationScenarioCancellationBranches(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	scenario, err := newVerificationScenarioDraft(t).NewVerificationScenario("scenario-1", time.Now())
	if err != nil {
		t.Fatalf("NewVerificationScenario() error = %v", err)
	}
	tests := []struct {
		name  string
		setup func(context.CancelFunc, *verificationScenarioRepositoryStub, *verificationRunExecutionStub)
	}{
		{
			name: "削除前に中断する",
			setup: func(cancel context.CancelFunc, repository *verificationScenarioRepositoryStub, _ *verificationRunExecutionStub) {
				repository.updateRunHook = cancel
			},
		},
		{
			name: "投入前に中断する",
			setup: func(cancel context.CancelFunc, _ *verificationScenarioRepositoryStub, execution *verificationRunExecutionStub) {
				execution.executeHook = func(calls int) {
					if calls == 2 {
						cancel()
					}
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			repository := runnableVerificationRunRepository(scenario)
			execution := runnableVerificationRunExecution(runnableVerificationRunSchema())
			tt.setup(cancel, repository, execution)
			useCase := NewVerificationScenarioUseCaseWithExecution(runnableVerificationRunProfiles(profile), repository, nil, execution)
			run, gotErr := useCase.RunVerificationScenario(ctx, scenario.ID, "run-1", func(domain.VerificationRunPhaseCount) {})
			if gotErr != nil {
				t.Fatalf("RunVerificationScenario() error = %v, want nil", gotErr)
			}
			if run.State != "canceled" {
				t.Errorf("State = %q, want %q", run.State, "canceled")
			}
		})
	}
}

// 検証シナリオ実行ウォームアップ分岐確認
func TestVerificationScenarioUseCaseRunVerificationScenarioWarmupBranches(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	scenario, err := newVerificationScenarioDraft(t).NewVerificationScenario("scenario-1", time.Now())
	if err != nil {
		t.Fatalf("NewVerificationScenario() error = %v", err)
	}
	scenario.Definition["warmupRuns"] = float64(1)
	repository := runnableVerificationRunRepository(scenario)
	execution := runnableVerificationRunExecution(runnableVerificationRunSchema())
	execution.executeErr = errors.New("measure")
	execution.executeErrAt = 34
	useCase := NewVerificationScenarioUseCaseWithExecution(runnableVerificationRunProfiles(profile), repository, nil, execution)
	_, gotErr := useCase.RunVerificationScenario(context.Background(), scenario.ID, "run-1", func(domain.VerificationRunPhaseCount) {})
	if gotErr == nil {
		t.Fatal("RunVerificationScenario() error = nil, want error")
	}
}

// 検証シナリオ実行ウォームアップ失敗確認
func TestVerificationScenarioUseCaseRunVerificationScenarioWarmupFailure(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	scenario, err := newVerificationScenarioDraft(t).NewVerificationScenario("scenario-1", time.Now())
	if err != nil {
		t.Fatalf("NewVerificationScenario() error = %v", err)
	}
	scenario.Definition["warmupRuns"] = float64(1)
	repository := runnableVerificationRunRepository(scenario)
	execution := runnableVerificationRunExecution(runnableVerificationRunSchema())
	execution.executeErr = errors.New("warmup")
	execution.executeErrAt = 33
	useCase := NewVerificationScenarioUseCaseWithExecution(runnableVerificationRunProfiles(profile), repository, nil, execution)
	_, gotErr := useCase.RunVerificationScenario(context.Background(), scenario.ID, "run-1", func(domain.VerificationRunPhaseCount) {})
	if gotErr == nil {
		t.Fatal("RunVerificationScenario() error = nil, want error")
	}
}

// 実行可能プロファイル生成
func runnableVerificationRunProfiles(profile domain.Profile) verificationScenarioProfilesStub {
	return verificationScenarioProfilesStub{
		profiles: []domain.Profile{
			profile,
		},
		activeID: stringPointer(profile.ID),
	}
}

// 実行可能リポジトリ生成
func runnableVerificationRunRepository(scenario domain.VerificationScenario) *verificationScenarioRepositoryStub {
	return &verificationScenarioRepositoryStub{
		scenario:       scenario,
		found:          true,
		workspaceState: "test",
		workspaceName:  "verification",
		workspaceFound: true,
		runState:       "prepared",
		runFound:       true,
		updateRunFound: true,
		saveRunFound:   true,
	}
}

// 状態更新失敗リポジトリ生成
func runnableVerificationRunRepositoryWithUpdateError(scenario domain.VerificationScenario) *verificationScenarioRepositoryStub {
	repository := runnableVerificationRunRepository(scenario)
	repository.updateRunErr = errors.New("update")

	return repository
}

// 削除前中断リポジトリ生成
func runnableVerificationRunRepositoryWithCancel(scenario domain.VerificationScenario) *verificationScenarioRepositoryStub {
	repository := runnableVerificationRunRepository(scenario)
	repository.updateRunHook = func() {}

	return repository
}

// 実行可能実行先生成
func runnableVerificationRunExecution(schema domain.Schema) *verificationRunExecutionStub {
	return &verificationRunExecutionStub{
		credential:      "secret",
		credentialFound: true,
		schema:          schema,
	}
}

// 実行可能スキーマ生成
func runnableVerificationRunSchema() domain.Schema {
	return domain.Schema{
		Tables: []domain.Table{
			{
				Namespace: "app",
				Name:      "orders",
				Columns: []domain.Column{
					{
						Name:         "id",
						DataType:     "bigint",
						IsPrimaryKey: true,
					},
				},
			},
			{
				Namespace: "app",
				Name:      "order_items",
				Columns: []domain.Column{
					{
						Name:         "id",
						DataType:     "bigint",
						IsPrimaryKey: true,
					},
				},
			},
		},
		ForeignKeys: []domain.ForeignKey{
			{
				FromTable:   "order_items",
				FromColumns: []string{"order_id"},
				ToTable:     "orders",
				ToColumns:   []string{"id"},
			},
		},
	}
}

// 投入SQL生成失敗スキーマ生成
func invalidInsertVerificationRunSchema() domain.Schema {
	schema := runnableVerificationRunSchema()
	schema.Tables[0].Columns[0].DefaultValue = stringPointer("generated")
	schema.Tables[1].Columns = append(schema.Tables[1].Columns, domain.Column{
		Name:     "order_id",
		DataType: "bigint",
	})

	return schema
}

// 中断済みコンテキスト生成
func canceledContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	return ctx
}

// 検証実行終端化失敗分岐確認
func TestVerificationScenarioUseCaseFinishVerificationRunAtomicallyFailures(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	tests := []struct {
		name       string
		profiles   verificationScenarioProfilesStub
		repository *verificationScenarioRepositoryStub
		run        domain.VerificationRun
		wantCode   apperr.Code
	}{
		{
			name: "実行IDなし",
			profiles: verificationScenarioProfilesStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID: stringPointer(profile.ID),
			},
			repository: &verificationScenarioRepositoryStub{},
			run:        domain.VerificationRun{},
			wantCode:   apperr.CodeValidationFailed,
		},
		{
			name: "保存失敗",
			profiles: verificationScenarioProfilesStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID: stringPointer(profile.ID),
			},
			repository: &verificationScenarioRepositoryStub{
				saveRunFound: true,
				saveRunErr:   errors.New("save"),
			},
			run:      newVerificationRun("scenario-1", "run-1"),
			wantCode: apperr.CodeScenarioStoreFailed,
		},
		{
			name: "保存対象なし",
			profiles: verificationScenarioProfilesStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID: stringPointer(profile.ID),
			},
			repository: &verificationScenarioRepositoryStub{},
			run:        newVerificationRun("scenario-1", "run-1"),
			wantCode:   apperr.CodeScenarioNotFound,
		},
		{
			name: "終端状態不整合",
			profiles: verificationScenarioProfilesStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID: stringPointer(profile.ID),
			},
			repository: &verificationScenarioRepositoryStub{
				saveRunFound: true,
			},
			run:      newVerificationRun("scenario-1", "run-1"),
			wantCode: apperr.CodeScenarioStoreFailed,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useCase := NewVerificationScenarioUseCase(tt.profiles, tt.repository)
			_, gotErr := useCase.finishVerificationRunAtomically(context.Background(), tt.run, "succeeded")
			if !apperr.IsCode(gotErr, tt.wantCode) {
				t.Errorf("finishVerificationRunAtomically() error = %v, want code %q", gotErr, tt.wantCode)
			}
		})
	}
	noResultUseCase := NewVerificationScenarioUseCase(
		verificationScenarioProfilesStub{
			profiles: []domain.Profile{profile},
			activeID: stringPointer(profile.ID),
		},
		verificationScenarioRepositoryWithoutWorkspaceState{},
	)
	_, noResultErr := noResultUseCase.finishVerificationRunAtomically(context.Background(), newVerificationRun("scenario-1", "run-1"), "succeeded")
	if !apperr.IsCode(noResultErr, apperr.CodeScenarioStoreFailed) {
		t.Errorf("finishVerificationRunAtomically() error = %v, want code %q", noResultErr, apperr.CodeScenarioStoreFailed)
	}
}

type synchronizedVerificationRunRepository struct {
	*repository.SQLiteVerificationScenarioRepository
	busyChecked chan struct{}
	releaseBusy chan struct{}
	createMu    sync.Mutex
}

// 並行時の実行使用中判定
func (r *synchronizedVerificationRunRepository) IsVerificationRunBusy(ctx context.Context, profileID, scenarioID string) (bool, error) {
	busy, err := r.SQLiteVerificationScenarioRepository.IsVerificationRunBusy(ctx, profileID, scenarioID)
	if err != nil || busy {
		return busy, err
	}

	r.busyChecked <- struct{}{}
	<-r.releaseBusy

	return false, nil
}

// 並行時の実行状態作成
func (r *synchronizedVerificationRunRepository) CreateVerificationRun(ctx context.Context, profileID, scenarioID, runID string) error {
	r.createMu.Lock()
	defer r.createMu.Unlock()

	return r.SQLiteVerificationScenarioRepository.CreateVerificationRun(ctx, profileID, scenarioID, runID)
}

type verificationScenarioRepositoryStub struct {
	scenarios              []domain.VerificationScenarioSummary
	runs                   []domain.VerificationRunSummary
	scenario               domain.VerificationScenario
	found                  bool
	err                    error
	getErr                 error
	getScenarioCalls       int
	listRunsErr            error
	listRunsCalls          int
	createErr              error
	profileID              string
	created                domain.VerificationScenario
	createCalls            int
	updated                domain.VerificationScenario
	updateCalls            int
	updateFound            bool
	updateErr              error
	deleteFound            bool
	deleteWorkspaceRemoved bool
	deleteBusy             bool
	deleteErr              error
	deleteCalls            int
	workspaceState         string
	workspaceName          string
	workspaceFound         bool
	workspaceErr           error
	savedWorkspaceStates   []string
	saveWorkspaceErrors    []error
	deleteWorkspaceCalls   int
	deleteWorkspaceErr     error
	currentScenarioID      string
	currentFound           bool
	currentErr             error
	saveCurrentErr         error
	deleteCurrentErr       error
	deleteCurrentCalls     int
	activeRunID            string
	activeRunState         string
	activeRunFound         bool
	activeRunErr           error
	runBusy                bool
	runBusyErr             error
	createRunErr           error
	createRunCalls         int
	createdRunID           string
	runScenarioID          string
	runState               string
	runFound               bool
	runErr                 error
	runDetail              domain.VerificationRun
	runDetailFound         bool
	runDetailErr           error
	runDetails             map[string]verificationRunDetail
	runProfileIDs          []string
	savedRun               domain.VerificationRun
	saveRunFound           bool
	saveRunErr             error
	saveRunCalls           int
	updateRunFound         bool
	updateRunErr           error
	updateRunHook          func()
	updateRunCalls         int
	cancelRunFound         bool
	cancelRunErr           error
	cancelRunCalls         int
	workspaces             map[string]verificationWorkspaceState
}

type verificationWorkspaceState struct {
	state string
	name  string
	found bool
	err   error
}

type verificationRunDetail struct {
	run   domain.VerificationRun
	found bool
	err   error
}

type verificationWorkspaceStub struct {
	createCalls int
	createErr   error
	deleteCalls int
	deleteErr   error
}

type verificationRunExecutionStub struct {
	credential      string
	credentialFound bool
	credentialErr   error
	schema          domain.Schema
	inspectErr      error
	executeErr      error
	executeErrAt    int
	executeCalls    int
	explainErr      error
	rawPlan         string
	statements      []string
	inspectHook     func()
	executeHook     func(int)
}

// 資格情報取得再現
func (s *verificationRunExecutionStub) GetCredential(string) (string, bool, error) {
	return s.credential, s.credentialFound, s.credentialErr
}

// スキーマ取得再現
func (s *verificationRunExecutionStub) InspectSchema(context.Context, domain.Profile, string) (domain.Schema, error) {
	if s.inspectHook != nil {
		s.inspectHook()
	}

	return s.schema, s.inspectErr
}

// SQL実行再現
func (s *verificationRunExecutionStub) ExecuteWorkspaceSQL(_ context.Context, _ domain.Profile, _ string, _ string, statement string, _ domain.WorkspaceSQLKind) (domain.WorkspaceSQLResult, error) {
	s.statements = append(s.statements, statement)
	s.executeCalls++
	if s.executeHook != nil {
		s.executeHook(s.executeCalls)
	}
	if s.executeErr != nil && s.executeCalls == s.executeErrAt {
		return domain.WorkspaceSQLResult{}, s.executeErr
	}

	return domain.WorkspaceSQLResult{
		ElapsedMS: 1,
		Rows: [][]any{
			{},
		},
	}, nil
}

// 実行計画取得再現
func (s *verificationRunExecutionStub) ExplainWorkspaceSQL(context.Context, domain.Profile, string, string, string) (string, error) {
	if s.rawPlan == "" {
		return `{"query_block":{"table":{"table_name":"orders"}}}`, s.explainErr
	}

	return s.rawPlan, s.explainErr
}

// プロファイル読込再現
func (s verificationScenarioProfilesStub) LoadProfiles() ([]domain.Profile, *string, error) {
	return s.profiles, s.activeID, s.err
}

// 資格情報取得再現
func (s verificationScenarioProfilesStub) GetCredential(string) (string, bool, error) {
	return s.credential, s.credentialFound, s.credentialErr
}

// スキーマ取得再現
func (s verificationScenarioProfilesStub) InspectSchema(context.Context, domain.Profile, string) (domain.Schema, error) {
	return s.schema, s.schemaErr
}

// シナリオ一覧取得再現
func (s *verificationScenarioRepositoryStub) ListVerificationScenarios(_ context.Context, profileID string) ([]domain.VerificationScenarioSummary, error) {
	s.profileID = profileID

	return s.scenarios, s.err
}

// 検証実行履歴一覧取得再現
func (s *verificationScenarioRepositoryStub) ListVerificationRuns(_ context.Context, profileID, scenarioID string) ([]domain.VerificationRunSummary, error) {
	s.listRunsCalls++
	s.profileID = profileID
	s.runScenarioID = scenarioID

	return s.runs, s.listRunsErr
}

// シナリオ詳細取得再現
func (s *verificationScenarioRepositoryStub) GetVerificationScenario(_ context.Context, profileID, _ string) (domain.VerificationScenario, bool, error) {
	s.getScenarioCalls++
	s.profileID = profileID

	if s.getErr != nil {
		return domain.VerificationScenario{}, false, s.getErr
	}

	return s.scenario, s.found, s.err
}

// シナリオ作成再現
func (s *verificationScenarioRepositoryStub) CreateVerificationScenario(_ context.Context, profileID string, scenario domain.VerificationScenario) error {
	s.profileID = profileID
	s.created = scenario
	s.createCalls++

	if s.createErr != nil {
		return s.createErr
	}

	return s.err
}

// シナリオ更新再現
func (s *verificationScenarioRepositoryStub) UpdateVerificationScenario(_ context.Context, profileID string, scenario domain.VerificationScenario) (bool, error) {
	s.profileID = profileID
	s.updated = scenario
	s.updateCalls++

	return s.updateFound, s.updateErr
}

// シナリオ削除再現
func (s *verificationScenarioRepositoryStub) DeleteVerificationScenario(_ context.Context, profileID, _ string, _ bool) (bool, bool, bool, error) {
	s.profileID = profileID
	s.deleteCalls++

	return s.deleteFound, s.deleteWorkspaceRemoved, s.deleteBusy, s.deleteErr
}

// ワークスペース状態取得再現
func (s *verificationScenarioRepositoryStub) GetVerificationWorkspace(_ context.Context, profileID, scenarioID string) (string, string, bool, error) {
	s.profileID = profileID
	if s.workspaces != nil {
		workspace := s.workspaces[scenarioID]

		return workspace.state, workspace.name, workspace.found, workspace.err
	}

	return s.workspaceState, s.workspaceName, s.workspaceFound, s.workspaceErr
}

// ワークスペース状態保存再現
func (s *verificationScenarioRepositoryStub) SaveVerificationWorkspace(_ context.Context, profileID, _ string, _ string, state string) error {
	s.profileID = profileID
	s.savedWorkspaceStates = append(s.savedWorkspaceStates, state)
	if len(s.saveWorkspaceErrors) == 0 {
		return nil
	}
	err := s.saveWorkspaceErrors[0]
	s.saveWorkspaceErrors = s.saveWorkspaceErrors[1:]

	return err
}

// ワークスペース状態削除再現
func (s *verificationScenarioRepositoryStub) DeleteVerificationWorkspace(context.Context, string, string) error {
	s.deleteWorkspaceCalls++

	return s.deleteWorkspaceErr
}

// 現在のワークスペース取得再現
func (s *verificationScenarioRepositoryStub) GetCurrentVerificationWorkspace(context.Context, string) (string, bool, error) {
	return s.currentScenarioID, s.currentFound, s.currentErr
}

// 現在のワークスペース保存再現
func (s *verificationScenarioRepositoryStub) SaveCurrentVerificationWorkspace(context.Context, string, string) error {
	return s.saveCurrentErr
}

// 現在のワークスペース削除再現
func (s *verificationScenarioRepositoryStub) DeleteCurrentVerificationWorkspace(context.Context, string, string) error {
	s.deleteCurrentCalls++

	return s.deleteCurrentErr
}

// 実行状態作成再現
func (s *verificationScenarioRepositoryStub) CreateVerificationRun(_ context.Context, _ string, scenarioID, runID string) error {
	s.createRunCalls++
	s.runScenarioID = scenarioID
	s.createdRunID = runID

	return s.createRunErr
}

// 実行状態取得再現
func (s *verificationScenarioRepositoryStub) GetVerificationRunState(context.Context, string, string) (string, string, bool, error) {
	return s.runScenarioID, s.runState, s.runFound, s.runErr
}

// 検証実行詳細取得再現
func (s *verificationScenarioRepositoryStub) GetVerificationRun(_ context.Context, profileID, runID string) (domain.VerificationRun, bool, error) {
	s.profileID = profileID
	s.runProfileIDs = append(s.runProfileIDs, profileID)
	if s.runDetails != nil {
		detail := s.runDetails[runID]

		return detail.run, detail.found, detail.err
	}

	return s.runDetail, s.runDetailFound, s.runDetailErr
}

// 検証実行結果保存再現
func (s *verificationScenarioRepositoryStub) SaveVerificationRunResult(_ context.Context, profileID string, run domain.VerificationRun) (bool, error) {
	s.profileID = profileID
	s.savedRun = run
	s.saveRunCalls++

	return s.saveRunFound, s.saveRunErr
}

// 実行終端化再現
func (s *verificationScenarioRepositoryStub) FinishVerificationRun(_ context.Context, profileID string, run domain.VerificationRun) (string, bool, error) {
	s.profileID = profileID
	s.savedRun = run
	s.saveRunCalls++
	if s.runState == "canceling" {
		run.State = "canceled"
		s.savedRun = run
	}

	return run.State, s.saveRunFound, s.saveRunErr
}

// 実行中run取得再現
func (s *verificationScenarioRepositoryStub) GetActiveVerificationRun(context.Context, string, string) (string, string, bool, error) {
	return s.activeRunID, s.activeRunState, s.activeRunFound, s.activeRunErr
}

// 実行状態更新再現
func (s *verificationScenarioRepositoryStub) UpdateVerificationRunState(context.Context, string, string, string) (bool, error) {
	s.updateRunCalls++
	if s.updateRunHook != nil {
		s.updateRunHook()
	}

	return s.updateRunFound, s.updateRunErr
}

// 実行中断状態更新再現
func (s *verificationScenarioRepositoryStub) CancelVerificationRun(context.Context, string, string) (bool, error) {
	s.cancelRunCalls++

	return s.cancelRunFound, s.cancelRunErr
}

// シナリオ使用中判定再現
func (*verificationScenarioRepositoryStub) IsVerificationScenarioBusy(context.Context, string, string) (bool, error) {
	return false, nil
}

// 実行使用中判定再現
func (s *verificationScenarioRepositoryStub) IsVerificationRunBusy(context.Context, string, string) (bool, error) {
	return s.runBusy, s.runBusyErr
}

// 外部ワークスペース作成再現
func (s *verificationWorkspaceStub) CreateWorkspace(context.Context, domain.Profile, string) error {
	s.createCalls++

	return s.createErr
}

// 外部ワークスペース削除再現
func (s *verificationWorkspaceStub) DeleteWorkspace(context.Context, domain.Profile, string) error {
	s.deleteCalls++

	return s.deleteErr
}

// 現在の検証ワークスペース取得検証
func TestVerificationScenarioUseCaseGetVerificationWorkspace(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	tests := []struct {
		name         string
		repository   verificationScenarioRepositoryStub
		profiles     []domain.Profile
		activeID     *string
		profilesErr  error
		withoutState bool
		wantMode     string
		wantRunID    *string
		wantCode     apperr.Code
	}{
		{
			name:     "通常モードを返す",
			wantMode: "normal",
		},
		{
			name: "testモードと実行中runを返す",
			repository: verificationScenarioRepositoryStub{
				currentScenarioID: "scenario-1",
				currentFound:      true,
				workspaceState:    "test",
				workspaceName:     verificationWorkspaceName(profile.ID, "scenario-1"),
				workspaceFound:    true,
				activeRunID:       "run-1",
				activeRunState:    "running",
				activeRunFound:    true,
			},
			wantMode:  "test",
			wantRunID: stringPointer("run-1"),
		},
		{
			name:        "プロファイル読込失敗を返す",
			profilesErr: errors.New("profiles failed"),
		},
		{
			name:     "アクティブプロファイルなしを拒否する",
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name:         "状態リポジトリ未対応を拒否する",
			withoutState: true,
			wantCode:     apperr.CodeScenarioStoreFailed,
		},
		{
			name: "現在ワークスペース取得失敗を分類する",
			repository: verificationScenarioRepositoryStub{
				currentErr: errors.New("sqlite failed"),
			},
			wantCode: apperr.CodeScenarioStoreFailed,
		},
		{
			name: "ワークスペース取得失敗を分類する",
			repository: verificationScenarioRepositoryStub{
				currentScenarioID: "scenario-1",
				currentFound:      true,
				workspaceErr:      errors.New("sqlite failed"),
			},
			wantCode: apperr.CodeScenarioStoreFailed,
		},
		{
			name: "不正な現在ワークスペースを通常モードにする",
			repository: verificationScenarioRepositoryStub{
				currentScenarioID: "scenario-1",
				currentFound:      true,
				workspaceFound:    true,
				workspaceState:    "inactive",
			},
			wantMode: "normal",
		},
		{
			name: "実行中run取得失敗を分類する",
			repository: verificationScenarioRepositoryStub{
				currentScenarioID: "scenario-1",
				currentFound:      true,
				workspaceState:    "test",
				workspaceName:     verificationWorkspaceName(profile.ID, "scenario-1"),
				workspaceFound:    true,
				activeRunErr:      errors.New("sqlite failed"),
			},
			wantCode: apperr.CodeScenarioStoreFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profiles := tt.profiles
			if profiles == nil && tt.profilesErr == nil {
				profiles = []domain.Profile{profile}
			}
			activeID := tt.activeID
			if activeID == nil && tt.profilesErr == nil && tt.wantCode != apperr.CodeProfileNotFound {
				activeID = stringPointer(profile.ID)
			}
			profileRepository := verificationScenarioProfilesStub{
				profiles: profiles,
				activeID: activeID,
				err:      tt.profilesErr,
			}
			var useCase *VerificationScenarioUseCase
			if tt.withoutState {
				useCase = NewVerificationScenarioUseCase(profileRepository, verificationScenarioRepositoryWithoutWorkspaceState{})
			} else {
				useCase = NewVerificationScenarioUseCase(profileRepository, &tt.repository)
			}

			got, getErr := useCase.GetVerificationWorkspace(context.Background())
			if tt.wantCode != "" {
				if !apperr.IsCode(getErr, tt.wantCode) {
					t.Errorf("GetVerificationWorkspace() error = %v, want code %q", getErr, tt.wantCode)
				}

				return
			}
			if tt.profilesErr != nil {
				if !errors.Is(getErr, tt.profilesErr) {
					t.Errorf("GetVerificationWorkspace() error = %v, want wrapped %v", getErr, tt.profilesErr)
				}

				return
			}
			if getErr != nil {
				t.Fatalf("GetVerificationWorkspace() error = %v", getErr)
			}
			if got.Mode != tt.wantMode {
				t.Errorf("Mode = %q, want %q", got.Mode, tt.wantMode)
			}
			if !reflect.DeepEqual(got.RunID, tt.wantRunID) {
				t.Errorf("RunID = %v, want %v", got.RunID, tt.wantRunID)
			}
		})
	}
}

// 再起動後ワークスペース通常化検証
func TestVerificationScenarioUseCaseRestartNormalizesVerificationWorkspace(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "127.0.0.1", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	stateRepository := repository.NewSQLiteVerificationScenarioRepository(t.TempDir())
	if err := stateRepository.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	scenario, err := newVerificationScenarioDraft(t).NewVerificationScenario("scenario-1", time.Now())
	if err != nil {
		t.Fatalf("NewVerificationScenario() error = %v", err)
	}
	if err := stateRepository.CreateVerificationScenario(context.Background(), profile.ID, scenario); err != nil {
		t.Fatalf("CreateVerificationScenario() error = %v", err)
	}
	profiles := verificationScenarioProfilesStub{
		profiles: []domain.Profile{profile},
		activeID: stringPointer(profile.ID),
	}
	beforeRestartWorkspace := &verificationWorkspaceStub{}
	beforeRestartUseCase := NewVerificationScenarioUseCase(profiles, stateRepository, beforeRestartWorkspace)
	workspaceName, err := beforeRestartUseCase.EnterVerificationWorkspace(context.Background(), scenario.ID)
	if err != nil {
		t.Fatalf("EnterVerificationWorkspace() error = %v", err)
	}
	if err := beforeRestartUseCase.PrepareVerificationRun(context.Background(), scenario.ID, "run-1"); err != nil {
		t.Fatalf("PrepareVerificationRun() error = %v", err)
	}
	if err := beforeRestartUseCase.UpdateVerificationRunState(context.Background(), "run-1", "running"); err != nil {
		t.Fatalf("UpdateVerificationRunState() error = %v", err)
	}

	if err := stateRepository.Initialize(context.Background()); err != nil {
		t.Fatalf("restart Initialize() error = %v", err)
	}
	afterRestartWorkspace := &verificationWorkspaceStub{}
	afterRestartUseCase := NewVerificationScenarioUseCase(profiles, stateRepository, afterRestartWorkspace)
	workspace, err := afterRestartUseCase.GetVerificationWorkspace(context.Background())
	if err != nil {
		t.Fatalf("GetVerificationWorkspace() error = %v", err)
	}
	if got := workspace.Mode; got != "normal" {
		t.Errorf("GetVerificationWorkspace() Mode = %q, want %q", got, "normal")
	}
	if workspace.ScenarioID != nil || workspace.WorkspaceName != nil || workspace.RunID != nil || workspace.RunState != nil {
		t.Errorf("GetVerificationWorkspace() = %#v, want normal workspace without test fields", workspace)
	}

	gotWorkspaceName, err := afterRestartUseCase.EnterVerificationWorkspace(context.Background(), scenario.ID)
	if err != nil {
		t.Fatalf("EnterVerificationWorkspace() after restart error = %v", err)
	}
	if gotWorkspaceName != workspaceName {
		t.Errorf("EnterVerificationWorkspace() after restart = %q, want %q", gotWorkspaceName, workspaceName)
	}
	if got := afterRestartWorkspace.createCalls; got != 0 {
		t.Errorf("CreateWorkspace() calls after restart = %d, want %d", got, 0)
	}
	_, runState, runFound, err := stateRepository.GetVerificationRunState(context.Background(), profile.ID, "run-1")
	if err != nil {
		t.Fatalf("GetVerificationRunState() error = %v", err)
	}
	if !runFound {
		t.Fatal("GetVerificationRunState() found = false, want true")
	}
	if runState != "canceled" {
		t.Errorf("GetVerificationRunState() state = %q, want %q", runState, "canceled")
	}
}

// 検証実行プレビューユースケース検証
func TestVerificationScenarioUseCasePreviewVerificationRun(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	draft := newVerificationScenarioDraft(t)
	profiles := verificationScenarioProfilesStub{
		profiles:        []domain.Profile{profile},
		activeID:        stringPointer("profile-1"),
		credential:      "secret",
		credentialFound: true,
		schema: domain.Schema{
			Tables: []domain.Table{
				{
					Namespace: "app",
					Name:      "orders",
					Columns: []domain.Column{
						{
							Name:         "id",
							DataType:     "bigint",
							IsPrimaryKey: true,
						},
					},
				},
				{
					Namespace: "app",
					Name:      "order_items",
					Columns: []domain.Column{
						{
							Name:         "id",
							DataType:     "bigint",
							IsPrimaryKey: true,
						},
					},
				},
			},
			ForeignKeys: []domain.ForeignKey{
				{
					Name:        "order_items_order",
					FromTable:   "order_items",
					FromColumns: []string{"order_id"},
					ToTable:     "orders",
					ToColumns:   []string{"id"},
				},
			},
		},
	}
	repository := &verificationScenarioRepositoryStub{}
	useCase := NewVerificationScenarioUseCaseWithPreview(profiles, repository, profiles)

	got, err := useCase.PreviewVerificationRun(context.Background(), "", &draft)
	if err != nil {
		t.Fatalf("PreviewVerificationRun() error = %v", err)
	}
	if !got.Ready || len(got.InsertOrder) != 2 || got.InsertOrder[0].Name != "orders" || got.InsertOrder[1].Name != "order_items" {
		t.Errorf("PreviewVerificationRun() = %#v, want ready parent-to-child preview", got)
	}
	if repository.createCalls != 0 || repository.updateCalls != 0 || repository.deleteCalls != 0 {
		t.Errorf("repository mutations = create:%d update:%d delete:%d, want all zero", repository.createCalls, repository.updateCalls, repository.deleteCalls)
	}

	_, err = useCase.PreviewVerificationRun(context.Background(), "scenario-1", &draft)
	if !apperr.IsCode(err, apperr.CodeValidationFailed) {
		t.Errorf("PreviewVerificationRun() error code = %q, want %q", apperr.As(err).Code, apperr.CodeValidationFailed)
	}
}

// 検証実行プレビューユースケース分岐検証
func TestVerificationScenarioUseCasePreviewVerificationRunBranches(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	draft := newVerificationScenarioDraft(t)
	scenario, err := draft.NewVerificationScenario("scenario-1", time.Now())
	if err != nil {
		t.Fatalf("NewVerificationScenario() error = %v", err)
	}
	schema := domain.Schema{Tables: []domain.Table{
		{
			Namespace: "app",
			Name:      "orders",
			Columns: []domain.Column{
				{
					Name:         "id",
					DataType:     "bigint",
					IsPrimaryKey: true,
				},
			},
		},
		{
			Namespace: "app",
			Name:      "order_items",
			Columns: []domain.Column{
				{
					Name:         "id",
					DataType:     "bigint",
					IsPrimaryKey: true,
				},
			},
		},
	}}

	tests := []struct {
		name          string
		scenarioID    string
		draft         *domain.VerificationScenarioDraft
		profiles      verificationScenarioProfilesStub
		repository    verificationScenarioRepositoryStub
		wantCode      apperr.Code
		wantSourceErr error
		wantReady     bool
	}{
		{
			name:       "保存済みと下書きの同時指定を拒否する",
			scenarioID: "scenario-1",
			draft:      &draft,
			wantCode:   apperr.CodeValidationFailed,
		},
		{
			name:          "プロファイル読込失敗を返す",
			draft:         &draft,
			profiles:      verificationScenarioProfilesStub{err: errors.New("profiles failed")},
			wantSourceErr: errors.New("profiles failed"),
		},
		{
			name:     "アクティブプロファイルなしを拒否する",
			draft:    &draft,
			profiles: verificationScenarioProfilesStub{profiles: []domain.Profile{profile}},
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name:  "下書き形式違反を拒否する",
			draft: &domain.VerificationScenarioDraft{},
			profiles: verificationScenarioProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			wantCode: apperr.CodeValidationFailed,
		},
		{
			name:       "保存済み読込失敗を変換する",
			scenarioID: "scenario-1",
			profiles: verificationScenarioProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			repository: verificationScenarioRepositoryStub{getErr: errors.New("sqlite failed")},
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
		{
			name:       "保存済み未発見を返す",
			scenarioID: "scenario-1",
			profiles: verificationScenarioProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			repository: verificationScenarioRepositoryStub{},
			wantCode:   apperr.CodeScenarioNotFound,
		},
		{
			name:       "保存済み形式違反を変換する",
			scenarioID: "scenario-1",
			profiles: verificationScenarioProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			repository: verificationScenarioRepositoryStub{
				found: true,
				scenario: domain.VerificationScenario{
					Name:         "検証",
					PrimaryTable: "orders",
					Definition:   map[string]any{},
				},
			},
			wantCode: apperr.CodeValidationFailed,
		},
		{
			name:  "資格情報取得失敗を変換する",
			draft: &draft,
			profiles: verificationScenarioProfilesStub{
				profiles:      []domain.Profile{profile},
				activeID:      stringPointer(profile.ID),
				credentialErr: errors.New("credential failed"),
			},
			wantCode: apperr.CodeCredentialUnavailable,
		},
		{
			name:  "資格情報未発見を返す",
			draft: &draft,
			profiles: verificationScenarioProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			wantCode: apperr.CodeCredentialUnavailable,
		},
		{
			name:  "スキーマ取得失敗を変換する",
			draft: &draft,
			profiles: verificationScenarioProfilesStub{
				profiles:        []domain.Profile{profile},
				activeID:        stringPointer(profile.ID),
				credential:      "secret",
				credentialFound: true,
				schemaErr:       errors.New("schema failed"),
			},
			wantCode: apperr.CodeSchemaLoadFailed,
		},
		{
			name:  "不正なスキーマを変換する",
			draft: &draft,
			profiles: verificationScenarioProfilesStub{
				profiles:        []domain.Profile{profile},
				activeID:        stringPointer(profile.ID),
				credential:      "secret",
				credentialFound: true,
				schema: domain.Schema{Tables: []domain.Table{
					{
						Namespace: "other",
						Name:      "orders",
					},
				}},
			},
			wantCode: apperr.CodeSchemaLoadFailed,
		},
		{
			name:  "下書きプレビューを返す",
			draft: &draft,
			profiles: verificationScenarioProfilesStub{
				profiles:        []domain.Profile{profile},
				activeID:        stringPointer(profile.ID),
				credential:      "secret",
				credentialFound: true,
				schema:          schema,
			},
			wantReady: true,
		},
		{
			name:       "保存済みプレビューを返す",
			scenarioID: "scenario-1",
			profiles: verificationScenarioProfilesStub{
				profiles:        []domain.Profile{profile},
				activeID:        stringPointer(profile.ID),
				credential:      "secret",
				credentialFound: true,
				schema:          schema,
			},
			repository: verificationScenarioRepositoryStub{
				found:    true,
				scenario: scenario,
			},
			wantReady: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := tt.repository
			useCase := NewVerificationScenarioUseCaseWithPreview(tt.profiles, &repository, tt.profiles)

			got, err := useCase.PreviewVerificationRun(context.Background(), tt.scenarioID, tt.draft)
			if tt.wantSourceErr != nil {
				if err == nil || err.Error() != tt.wantSourceErr.Error() {
					t.Errorf("PreviewVerificationRun() error = %v, want %v", err, tt.wantSourceErr)
				}

				return
			}
			if tt.wantCode != "" {
				if !apperr.IsCode(err, tt.wantCode) {
					t.Errorf("PreviewVerificationRun() error code = %v, want %v", apperr.As(err), tt.wantCode)
				}

				return
			}
			if err != nil {
				t.Fatalf("PreviewVerificationRun() error = %v", err)
			}
			if got.Ready != tt.wantReady {
				t.Errorf("Ready = %v, want %v", got.Ready, tt.wantReady)
			}
			if repository.createCalls != 0 || repository.updateCalls != 0 || repository.deleteCalls != 0 {
				t.Errorf("repository mutations = create:%d update:%d delete:%d, want all zero", repository.createCalls, repository.updateCalls, repository.deleteCalls)
			}
		})
	}
}

// プレビュー入力エラー変換検証
func TestPreviewValidationError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantCode apperr.Code
	}{
		{
			name:     "主キー生成規則不足を専用コードへ変換する",
			err:      domain.ErrPrimaryKeyRequired,
			wantCode: apperr.CodePrimaryKeyRequired,
		},
		{
			name:     "その他の形式違反を検証失敗へ変換する",
			err:      domain.ErrInvalidVerificationScenarioDraft,
			wantCode: apperr.CodeValidationFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := previewValidationError(tt.err); !apperr.IsCode(got, tt.wantCode) {
				t.Errorf("previewValidationError() code = %v, want %v", apperr.As(got), tt.wantCode)
			}
		})
	}
}

// プレビュー依存未注入検証
func TestVerificationScenarioUseCasePreviewVerificationRunWithoutPreviewRepository(t *testing.T) {
	draft := newVerificationScenarioDraft(t)
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	tests := []struct {
		name string
	}{
		{
			name: "プレビュー専用依存未注入を安全に拒否する",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useCase := NewVerificationScenarioUseCase(verificationScenarioProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			}, &verificationScenarioRepositoryStub{})

			_, got := useCase.PreviewVerificationRun(context.Background(), "", &draft)
			if !apperr.IsCode(got, apperr.CodeSchemaLoadFailed) {
				t.Errorf("PreviewVerificationRun() error code = %v, want %v", apperr.As(got), apperr.CodeSchemaLoadFailed)
			}
		})
	}
}

// シナリオ作成ユースケース検証
func TestVerificationScenarioUseCaseCreateVerificationScenario(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	draft := newVerificationScenarioDraft(t)
	tests := []struct {
		name            string
		profiles        []domain.Profile
		activeID        *string
		profilesErr     error
		repositoryErr   error
		draft           domain.VerificationScenarioDraft
		wantCode        apperr.Code
		wantCreateCalls int
	}{
		{
			name: "作成内容をアクティブプロファイルへ渡す",
			profiles: []domain.Profile{
				profile,
			},
			activeID:        stringPointer(profile.ID),
			draft:           draft,
			wantCreateCalls: 1,
		},
		{
			name:        "プロファイル読込失敗",
			profilesErr: errors.New("read profiles failed"),
			draft:       draft,
		},
		{
			name: "アクティブプロファイルなし",
			profiles: []domain.Profile{
				profile,
			},
			wantCode: apperr.CodeProfileNotFound,
			draft:    draft,
		},
		{
			name: "保存失敗",
			profiles: []domain.Profile{
				profile,
			},
			activeID:        stringPointer(profile.ID),
			repositoryErr:   errors.New("sqlite path=/private/secret"),
			wantCode:        apperr.CodeScenarioStoreFailed,
			draft:           draft,
			wantCreateCalls: 1,
		},
		{
			name: "下書き形式違反",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			draft: domain.VerificationScenarioDraft{
				Name:         "検証",
				PrimaryTable: "orders",
				Definition:   map[string]any{},
			},
			wantCode: apperr.CodeValidationFailed,
		},
		{
			name: "主対象の一意生成規則不足",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			draft: domain.VerificationScenarioDraft{
				Name:         "検証",
				PrimaryTable: "orders",
				Definition: map[string]any{
					"childTables": []any{},
					"rowCounts": map[string]any{
						"orders": float64(1),
					},
					"columnGenerators": map[string]any{
						"orders": map[string]any{"id": map[string]any{"kind": "fixed"}},
					},
					"sql":              []any{"SELECT 1"},
					"warmupRuns":       float64(0),
					"iterations":       float64(1),
					"timeLimitSeconds": float64(1),
				},
			},
			wantCode: apperr.CodePrimaryKeyRequired,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := &verificationScenarioRepositoryStub{err: tt.repositoryErr}
			profiles := verificationScenarioProfilesStub{
				profiles: tt.profiles,
				activeID: tt.activeID,
				err:      tt.profilesErr,
			}
			useCase := NewVerificationScenarioUseCase(profiles, repository)

			got, err := useCase.CreateVerificationScenario(context.Background(), tt.draft)
			if tt.profilesErr != nil {
				if !errors.Is(err, tt.profilesErr) {
					t.Errorf("CreateVerificationScenario() error = %v, want wrapped %v", err, tt.profilesErr)
				}

				return
			}
			if tt.wantCode != "" {
				if !apperr.IsCode(err, tt.wantCode) {
					t.Errorf("CreateVerificationScenario() error code = %v, want %v", apperr.As(err), tt.wantCode)
				}
			} else if err != nil {
				t.Fatalf("CreateVerificationScenario() error = %v", err)
			} else {
				if got.ID == "" {
					t.Error("CreateVerificationScenario() ID is empty, want UUID")
				}
				if got.Name != tt.draft.Name || got.PrimaryTable != tt.draft.PrimaryTable {
					t.Errorf("CreateVerificationScenario() = %#v, want draft name and primary table", got)
				}
				if got.WorkspaceName != nil {
					t.Errorf("WorkspaceName = %v, want nil", got.WorkspaceName)
				}
				if got.CreatedAt.Location() != time.UTC || !got.CreatedAt.Equal(got.UpdatedAt) {
					t.Errorf("timestamps = %v, %v, want equal UTC timestamps", got.CreatedAt, got.UpdatedAt)
				}
				if repository.profileID != profile.ID {
					t.Errorf("CreateVerificationScenario() profile ID = %q, want %q", repository.profileID, profile.ID)
				}
				if !reflect.DeepEqual(repository.created, got) {
					t.Errorf("CreateVerificationScenario() repository scenario = %#v, want %#v", repository.created, got)
				}
			}
			if repository.createCalls != tt.wantCreateCalls {
				t.Errorf("CreateVerificationScenario() repository calls = %d, want %d", repository.createCalls, tt.wantCreateCalls)
			}
		})
	}
}

// 有効なシナリオ下書き生成
func newVerificationScenarioDraft(t *testing.T) domain.VerificationScenarioDraft {
	t.Helper()
	draft, err := domain.NewVerificationScenarioDraft("検証", "orders", verificationScenarioDefinition())
	if err != nil {
		t.Fatalf("NewVerificationScenarioDraft() error = %v", err)
	}

	return draft
}

// 有効なシナリオ定義生成
func verificationScenarioDefinition() map[string]any {
	return map[string]any{
		"childTables": []string{"order_items"},
		"rowCounts": map[string]int{
			"orders":      10,
			"order_items": 20,
		},
		"columnGenerators": map[string]map[string]map[string]string{
			"orders": {
				"id": {"kind": "sequence"},
			},
			"order_items": {
				"id": {"kind": "uuid"},
			},
		},
		"sql":              []string{"SELECT * FROM orders WHERE id = ?"},
		"warmupRuns":       0,
		"iterations":       1,
		"timeLimitSeconds": 1,
	}
}

// 検証実行補助関数確認
func TestVerificationRunHelpers(t *testing.T) {
	defaultColumn := domain.Column{
		Name:     "id",
		DataType: "integer",
	}
	defaultValue := stringPointer("generated")
	tests := []struct {
		name  string
		check func(t *testing.T)
	}{
		{
			name: "識別子をDB種別ごとに引用する",
			check: func(t *testing.T) {
				if got, want := verificationRunIdentifier(domain.DBTypeMySQL, "a`b"), "`a``b`"; got != want {
					t.Errorf("verificationRunIdentifier() = %q, want %q", got, want)
				}
				if got, want := verificationRunIdentifier(domain.DBTypePostgres, `a"b`), `"a""b"`; got != want {
					t.Errorf("verificationRunIdentifier() = %q, want %q", got, want)
				}
			},
		},
		{
			name: "列型ごとの決定値を生成する",
			check: func(t *testing.T) {
				values := map[string]string{
					"boolean":   "FALSE",
					"uuid":      "'00000000-0000-0000-0000-000000000002'",
					"json":      "'{\"value\":2}'",
					"date":      "'2020-01-02'",
					"timestamp": "'2020-01-01 00:00:02'",
					"varchar":   "'v2'",
					"integer":   "2",
				}
				for dataType, want := range values {
					if got := verificationRunColumnValue(dataType, 2); got != want {
						t.Errorf("verificationRunColumnValue(%q) = %q, want %q", dataType, got, want)
					}
				}
				if got, want := verificationRunColumnValue("boolean", 1), "TRUE"; got != want {
					t.Errorf("verificationRunColumnValue() = %q, want %q", got, want)
				}
			},
		},
		{
			name: "外部キー生成可否と参照先を判定する",
			check: func(t *testing.T) {
				tables := []domain.VerificationRunPlanTable{
					{
						Name:     "parents",
						RowCount: 2,
						Columns: []domain.Column{
							defaultColumn,
						},
					},
				}
				key := domain.ForeignKey{
					FromTable:   "children",
					FromColumns: []string{"parent_id"},
					ToTable:     "parents",
					ToColumns:   []string{"id"},
				}
				if got := verificationRunCanGenerateForeignKey(tables, key); !got {
					t.Error("verificationRunCanGenerateForeignKey() = false, want true")
				}
				if got := verificationRunCanGenerateForeignKey(tables, domain.ForeignKey{
					FromColumns: []string{
						"a",
						"b",
					},
					ToColumns: []string{"id"},
				}); got {
					t.Error("verificationRunCanGenerateForeignKey() = true, want false")
				}
				if got := verificationRunCanGenerateForeignKey([]domain.VerificationRunPlanTable{
					{
						Name: "parents",
						Columns: []domain.Column{
							{
								Name:         "id",
								DefaultValue: defaultValue,
							},
						},
					},
				}, key); got {
					t.Error("verificationRunCanGenerateForeignKey() = true, want false")
				}
				if got := verificationRunCanGenerateForeignKey([]domain.VerificationRunPlanTable{{Name: "other"}}, key); got {
					t.Error("verificationRunCanGenerateForeignKey() = true, want false")
				}
				if got := verificationRunCanGenerateForeignKey([]domain.VerificationRunPlanTable{{Name: "parents"}}, key); got {
					t.Error("verificationRunCanGenerateForeignKey() = true, want false")
				}
				if _, found := verificationRunForeignKey("children", "other", []domain.ForeignKey{key}); found {
					t.Error("verificationRunForeignKey() found = true, want false")
				}
				if got := verificationRunTableRows(tables, "missing"); got != 0 {
					t.Errorf("verificationRunTableRows() = %d, want 0", got)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, tt.check)
	}
}

// シナリオ詳細ユースケース検証
func TestVerificationScenarioUseCaseGetVerificationScenario(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	scenario, err := domain.NewVerificationScenario("scenario-1", "検証", "orders", []byte(`{"rowCounts":{"orders":10}}`), nil, time.Date(2026, time.August, 8, 11, 0, 0, 0, time.UTC), time.Date(2026, time.August, 8, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("NewVerificationScenario() error = %v", err)
	}
	tests := []struct {
		name        string
		profiles    []domain.Profile
		activeID    *string
		profilesErr error
		repository  verificationScenarioRepositoryStub
		want        domain.VerificationScenario
		wantCode    apperr.Code
	}{
		{
			name: "詳細返却",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				scenario: scenario,
				found:    true,
			},
			want: scenario,
		},
		{
			name:        "プロファイル読込失敗",
			profilesErr: errors.New("read profiles failed"),
		},
		{
			name: "アクティブプロファイルなし",
			profiles: []domain.Profile{
				profile,
			},
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name: "他プロファイルのシナリオ",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			wantCode: apperr.CodeScenarioNotFound,
		},
		{
			name: "ストア障害",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				err: errors.New("sqlite path=/private/secret"),
			},
			wantCode: apperr.CodeScenarioStoreFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := tt.repository
			profiles := verificationScenarioProfilesStub{
				profiles: tt.profiles,
				activeID: tt.activeID,
				err:      tt.profilesErr,
			}
			useCase := NewVerificationScenarioUseCase(profiles, &repository)

			got, err := useCase.GetVerificationScenario(context.Background(), "scenario-1")
			if tt.profilesErr != nil {
				if !errors.Is(err, tt.profilesErr) {
					t.Errorf("GetVerificationScenario() error = %v, want wrapped %v", err, tt.profilesErr)
				}

				return
			}
			if tt.wantCode != "" {
				if !apperr.IsCode(err, tt.wantCode) {
					t.Errorf("GetVerificationScenario() error code = %v, want %v", apperr.As(err), tt.wantCode)
				}

				return
			}
			if err != nil {
				t.Fatalf("GetVerificationScenario() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("GetVerificationScenario() = %#v, want %#v", got, tt.want)
			}
			if repository.profileID != profile.ID {
				t.Errorf("GetVerificationScenario() profile ID = %q, want %q", repository.profileID, profile.ID)
			}
		})
	}
}

// シナリオ複製ユースケース検証
func TestVerificationScenarioUseCaseDuplicateVerificationScenario(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	workspaceName := "verification_orders"
	existing := domain.VerificationScenario{
		ID:            "scenario-1",
		Name:          "検証",
		PrimaryTable:  "orders",
		Definition:    verificationScenarioDefinition(),
		WorkspaceName: &workspaceName,
		CreatedAt:     time.Date(2026, time.August, 8, 11, 0, 0, 0, time.UTC),
		UpdatedAt:     time.Date(2026, time.August, 8, 12, 0, 0, 0, time.UTC),
	}
	expectedDefinition := newVerificationScenarioDraft(t).Definition
	tests := []struct {
		name            string
		profiles        []domain.Profile
		activeID        *string
		profilesErr     error
		repository      verificationScenarioRepositoryStub
		wantCode        apperr.Code
		wantCreateCalls int
	}{
		{
			name: "同一アクティブプロファイルへ定義だけを複製する",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				scenario: existing,
				found:    true,
			},
			wantCreateCalls: 1,
		},
		{
			name:        "プロファイル読込失敗",
			profilesErr: errors.New("read profiles failed"),
		},
		{
			name: "他プロファイルのシナリオを見つけない",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			wantCode: apperr.CodeScenarioNotFound,
		},
		{
			name: "詳細取得失敗",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				getErr: errors.New("sqlite path=/private/secret"),
			},
			wantCode: apperr.CodeScenarioStoreFailed,
		},
		{
			name: "アクティブプロファイルなし",
			profiles: []domain.Profile{
				profile,
			},
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name: "保存失敗",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				scenario:  existing,
				found:     true,
				createErr: errors.New("sqlite path=/private/secret"),
			},
			wantCode:        apperr.CodeScenarioStoreFailed,
			wantCreateCalls: 1,
		},
		{
			name: "保存済みシナリオの形式違反",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				scenario: domain.VerificationScenario{
					Name:         "検証",
					PrimaryTable: "orders",
					Definition:   map[string]any{},
				},
				found: true,
			},
			wantCode: apperr.CodeValidationFailed,
		},
		{
			name: "保存済みシナリオの主対象PK不足",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				scenario: domain.VerificationScenario{
					Name:         "検証",
					PrimaryTable: "orders",
					Definition: map[string]any{
						"childTables": []any{},
						"rowCounts": map[string]any{
							"orders": float64(1),
						},
						"columnGenerators": map[string]any{
							"orders": map[string]any{"id": map[string]any{"kind": "fixed"}},
						},
						"sql":              []any{"SELECT 1"},
						"warmupRuns":       float64(0),
						"iterations":       float64(1),
						"timeLimitSeconds": float64(1),
					},
				},
				found: true,
			},
			wantCode: apperr.CodePrimaryKeyRequired,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := tt.repository
			profiles := verificationScenarioProfilesStub{
				profiles: tt.profiles,
				activeID: tt.activeID,
				err:      tt.profilesErr,
			}
			useCase := NewVerificationScenarioUseCase(profiles, &repository)

			got, err := useCase.DuplicateVerificationScenario(context.Background(), "scenario-1")
			if tt.profilesErr != nil {
				if !errors.Is(err, tt.profilesErr) {
					t.Errorf("DuplicateVerificationScenario() error = %v, want wrapped %v", err, tt.profilesErr)
				}

				return
			}
			if tt.wantCode != "" {
				if !apperr.IsCode(err, tt.wantCode) {
					t.Errorf("DuplicateVerificationScenario() error code = %v, want %v", apperr.As(err), tt.wantCode)
				}
			} else if err != nil {
				t.Fatalf("DuplicateVerificationScenario() error = %v", err)
			} else {
				if got.ID == existing.ID || got.ID == "" {
					t.Errorf("ID = %q, want new non-empty ID", got.ID)
				}
				if got.Name != existing.Name || got.PrimaryTable != existing.PrimaryTable || !reflect.DeepEqual(got.Definition, expectedDefinition) {
					t.Errorf("DuplicateVerificationScenario() = %#v, want copied definition", got)
				}
				if got.WorkspaceName != nil {
					t.Errorf("WorkspaceName = %v, want nil", got.WorkspaceName)
				}
				if !reflect.DeepEqual(repository.created, got) {
					t.Errorf("CreateVerificationScenario() scenario = %#v, want %#v", repository.created, got)
				}
				if repository.profileID != profile.ID {
					t.Errorf("CreateVerificationScenario() profile ID = %q, want %q", repository.profileID, profile.ID)
				}
			}
			if repository.createCalls != tt.wantCreateCalls {
				t.Errorf("CreateVerificationScenario() calls = %d, want %d", repository.createCalls, tt.wantCreateCalls)
			}
		})
	}
}

// シナリオ更新ユースケース検証
func TestVerificationScenarioUseCaseUpdateVerificationScenario(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	workspaceName := "verification_orders"
	existing := domain.VerificationScenario{
		ID:            "scenario-1",
		Name:          "更新前",
		PrimaryTable:  "orders",
		Definition:    verificationScenarioDefinition(),
		WorkspaceName: &workspaceName,
		CreatedAt:     time.Date(2026, time.August, 8, 11, 0, 0, 0, time.UTC),
		UpdatedAt:     time.Date(2026, time.August, 8, 12, 0, 0, 0, time.UTC),
	}
	draft := newVerificationScenarioDraft(t)
	tests := []struct {
		name            string
		profiles        []domain.Profile
		activeID        *string
		profilesErr     error
		repository      verificationScenarioRepositoryStub
		draft           domain.VerificationScenarioDraft
		wantCode        apperr.Code
		wantUpdateCalls int
	}{
		{
			name: "ID作成日時ワークスペースを保持して更新する",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				scenario:    existing,
				found:       true,
				updateFound: true,
			},
			draft:           draft,
			wantUpdateCalls: 1,
		},
		{
			name:        "プロファイル読込失敗",
			profilesErr: errors.New("read profiles failed"),
			draft:       draft,
		},
		{
			name: "他プロファイルのシナリオを見つけない",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			draft:    draft,
			wantCode: apperr.CodeScenarioNotFound,
		},
		{
			name: "アクティブプロファイルなし",
			profiles: []domain.Profile{
				profile,
			},
			draft:    draft,
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name: "主対象の一意生成規則不足",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			draft: domain.VerificationScenarioDraft{
				Name:         "検証",
				PrimaryTable: "orders",
				Definition: map[string]any{
					"childTables": []any{},
					"rowCounts": map[string]any{
						"orders": float64(1),
					},
					"columnGenerators": map[string]any{
						"orders": map[string]any{"id": map[string]any{"kind": "fixed"}},
					},
					"sql":              []any{"SELECT 1"},
					"warmupRuns":       float64(0),
					"iterations":       float64(1),
					"timeLimitSeconds": float64(1),
				},
			},
			wantCode: apperr.CodePrimaryKeyRequired,
		},
		{
			name: "詳細取得のストア障害",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				err: errors.New("sqlite path=/private/secret"),
			},
			draft:    draft,
			wantCode: apperr.CodeScenarioStoreFailed,
		},
		{
			name: "不正な保存済みIDを拒否する",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				scenario:    domain.VerificationScenario{},
				found:       true,
				updateFound: true,
			},
			draft:    draft,
			wantCode: apperr.CodeValidationFailed,
		},
		{
			name: "更新競合で対象が消えた場合は見つからない",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				scenario: existing,
				found:    true,
			},
			draft:           draft,
			wantCode:        apperr.CodeScenarioNotFound,
			wantUpdateCalls: 1,
		},
		{
			name: "ストア障害",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				scenario:  existing,
				found:     true,
				updateErr: errors.New("sqlite path=/private/secret"),
			},
			draft:           draft,
			wantCode:        apperr.CodeScenarioStoreFailed,
			wantUpdateCalls: 1,
		},
		{
			name: "下書き形式違反",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			draft: domain.VerificationScenarioDraft{
				Name:         "検証",
				PrimaryTable: "orders",
				Definition:   map[string]any{},
			},
			wantCode: apperr.CodeValidationFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := tt.repository
			profiles := verificationScenarioProfilesStub{
				profiles: tt.profiles,
				activeID: tt.activeID,
				err:      tt.profilesErr,
			}
			useCase := NewVerificationScenarioUseCase(profiles, &repository)

			got, err := useCase.UpdateVerificationScenario(context.Background(), "scenario-1", tt.draft)
			if tt.profilesErr != nil {
				if !errors.Is(err, tt.profilesErr) {
					t.Errorf("UpdateVerificationScenario() error = %v, want wrapped %v", err, tt.profilesErr)
				}

				return
			}
			if tt.wantCode != "" {
				if !apperr.IsCode(err, tt.wantCode) {
					t.Errorf("UpdateVerificationScenario() error code = %v, want %v", apperr.As(err), tt.wantCode)
				}
			} else if err != nil {
				t.Fatalf("UpdateVerificationScenario() error = %v", err)
			} else {
				if got.ID != existing.ID || !got.CreatedAt.Equal(existing.CreatedAt) || got.WorkspaceName != existing.WorkspaceName {
					t.Errorf("UpdateVerificationScenario() = %#v, want preserved identity and workspace", got)
				}
				if got.UpdatedAt.Location() != time.UTC || got.UpdatedAt.IsZero() {
					t.Errorf("UpdatedAt = %v, want non-zero UTC time", got.UpdatedAt)
				}
				if !reflect.DeepEqual(repository.updated, got) {
					t.Errorf("UpdateVerificationScenario() repository scenario = %#v, want %#v", repository.updated, got)
				}
			}
			if repository.updateCalls != tt.wantUpdateCalls {
				t.Errorf("UpdateVerificationScenario() repository calls = %d, want %d", repository.updateCalls, tt.wantUpdateCalls)
			}
		})
	}
}

// シナリオ削除ユースケース検証
func TestVerificationScenarioUseCaseDeleteVerificationScenario(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	tests := []struct {
		name                 string
		profiles             []domain.Profile
		activeID             *string
		profilesErr          error
		repository           verificationScenarioRepositoryStub
		wantWorkspaceRemoved bool
		wantCode             apperr.Code
		wantErr              string
		wantDeleteCalls      int
	}{
		{
			name: "workspace削除結果を返す",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				deleteFound:            true,
				deleteWorkspaceRemoved: true,
			},
			wantWorkspaceRemoved: true,
			wantDeleteCalls:      1,
		},
		{
			name: "使用中シナリオを拒否する",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				deleteBusy: true,
			},
			wantCode:        apperr.CodeScenarioBusy,
			wantDeleteCalls: 1,
		},
		{
			name: "存在しないシナリオを返す",
			profiles: []domain.Profile{
				profile,
			},
			activeID:        stringPointer(profile.ID),
			wantCode:        apperr.CodeScenarioNotFound,
			wantDeleteCalls: 1,
		},
		{
			name: "ストア障害を安全に変換する",
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				deleteErr: errors.New("sqlite path=/private/secret"),
			},
			wantCode:        apperr.CodeScenarioStoreFailed,
			wantDeleteCalls: 1,
		},
		{
			name:            "プロファイル読込失敗を返す",
			profilesErr:     errors.New("profile load failed"),
			wantErr:         "profile load failed",
			wantDeleteCalls: 0,
		},
		{
			name: "アクティブプロファイル不在を拒否する",
			profiles: []domain.Profile{
				profile,
			},
			wantCode:        apperr.CodeProfileNotFound,
			wantDeleteCalls: 0,
		},
		{
			name: "アクティブプロファイル不一致を拒否する",
			profiles: []domain.Profile{
				profile,
			},
			activeID:        stringPointer("profile-2"),
			wantCode:        apperr.CodeProfileNotFound,
			wantDeleteCalls: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := tt.repository
			useCase := NewVerificationScenarioUseCase(verificationScenarioProfilesStub{
				profiles: tt.profiles,
				activeID: tt.activeID,
				err:      tt.profilesErr,
			}, &repository)

			got, err := useCase.DeleteVerificationScenario(context.Background(), "scenario-1", true)
			if tt.wantCode != "" {
				if !apperr.IsCode(err, tt.wantCode) {
					t.Errorf("DeleteVerificationScenario() error code = %v, want %v", apperr.As(err), tt.wantCode)
				}
			} else if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Errorf("DeleteVerificationScenario() error = %v, want text %q", err, tt.wantErr)
				}
			} else if err != nil {
				t.Fatalf("DeleteVerificationScenario() error = %v", err)
			} else if got != tt.wantWorkspaceRemoved {
				t.Errorf("DeleteVerificationScenario() = %v, want %v", got, tt.wantWorkspaceRemoved)
			}
			if repository.deleteCalls != tt.wantDeleteCalls {
				t.Errorf("DeleteVerificationScenario() repository calls = %d, want %d", repository.deleteCalls, tt.wantDeleteCalls)
			}
		})
	}
}

// シナリオ削除の実行中判定と作成中補償検証
func TestVerificationScenarioUseCaseDeleteVerificationScenarioWorkspaceCoordination(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	tests := []struct {
		name                    string
		workspaceState          string
		workspaceErr            error
		runBusy                 bool
		runBusyErr              error
		keepWorkspace           bool
		workspaceNil            bool
		saveWorkspaceErr        error
		workspaceDeleteErr      error
		workspaceName           string
		stateDeleteErr          error
		wantCode                apperr.Code
		wantRemoved             bool
		wantSavedStates         []string
		wantExternalDeleteCalls int
		wantStateDeleteCalls    int
		wantScenarioDeleteCalls int
	}{
		{
			name:                    "想定外workspace名は副作用なしで拒否する",
			workspaceState:          "inactive",
			workspaceName:           "db_checker_v_profile_scenario",
			wantCode:                apperr.CodeVerificationNamespaceFailed,
			wantExternalDeleteCalls: 0,
			wantStateDeleteCalls:    0,
			wantScenarioDeleteCalls: 0,
		},
		{
			name:                    "ワークスペース状態取得失敗は副作用なしで返す",
			workspaceErr:            errors.New("sqlite failed"),
			wantCode:                apperr.CodeScenarioStoreFailed,
			wantExternalDeleteCalls: 0,
			wantStateDeleteCalls:    0,
			wantScenarioDeleteCalls: 0,
		},
		{
			name:                    "prepared実行中は副作用なしで拒否する",
			workspaceState:          "inactive",
			runBusy:                 true,
			wantCode:                apperr.CodeScenarioBusy,
			wantExternalDeleteCalls: 0,
			wantStateDeleteCalls:    0,
			wantScenarioDeleteCalls: 0,
		},
		{
			name:                    "running実行中は副作用なしで拒否する",
			workspaceState:          "inactive",
			runBusy:                 true,
			wantCode:                apperr.CodeScenarioBusy,
			wantExternalDeleteCalls: 0,
			wantStateDeleteCalls:    0,
			wantScenarioDeleteCalls: 0,
		},
		{
			name:                    "canceling実行中は副作用なしで拒否する",
			workspaceState:          "inactive",
			runBusy:                 true,
			wantCode:                apperr.CodeScenarioBusy,
			wantExternalDeleteCalls: 0,
			wantStateDeleteCalls:    0,
			wantScenarioDeleteCalls: 0,
		},
		{
			name:                    "実行状態取得失敗は副作用なしで返す",
			workspaceState:          "inactive",
			runBusyErr:              errors.New("sqlite failed"),
			wantCode:                apperr.CodeScenarioStoreFailed,
			wantExternalDeleteCalls: 0,
			wantStateDeleteCalls:    0,
			wantScenarioDeleteCalls: 0,
		},
		{
			name:                    "workspaceを残す指定では副作用なしで拒否する",
			workspaceState:          "inactive",
			keepWorkspace:           true,
			wantCode:                apperr.CodeScenarioBusy,
			wantExternalDeleteCalls: 0,
			wantStateDeleteCalls:    0,
			wantScenarioDeleteCalls: 0,
		},
		{
			name:                    "active workspaceは副作用なしで拒否する",
			workspaceState:          "active",
			wantCode:                apperr.CodeScenarioBusy,
			wantExternalDeleteCalls: 0,
			wantStateDeleteCalls:    0,
			wantScenarioDeleteCalls: 0,
		},
		{
			name:                    "外部workspace未注入では副作用なしで返す",
			workspaceState:          "inactive",
			workspaceNil:            true,
			wantCode:                apperr.CodeVerificationNamespaceFailed,
			wantExternalDeleteCalls: 0,
			wantStateDeleteCalls:    0,
			wantScenarioDeleteCalls: 0,
		},
		{
			name:                    "deleting保存失敗では外部削除しない",
			workspaceState:          "inactive",
			saveWorkspaceErr:        errors.New("sqlite failed"),
			wantCode:                apperr.CodeScenarioStoreFailed,
			wantSavedStates:         []string{"deleting"},
			wantExternalDeleteCalls: 0,
			wantStateDeleteCalls:    0,
			wantScenarioDeleteCalls: 0,
		},
		{
			name:                    "creating状態を補償削除してシナリオを削除する",
			workspaceState:          "creating",
			wantRemoved:             true,
			wantSavedStates:         []string{"deleting"},
			wantExternalDeleteCalls: 1,
			wantStateDeleteCalls:    1,
			wantScenarioDeleteCalls: 1,
		},
		{
			name:                    "workspace状態削除失敗ではシナリオを残す",
			workspaceState:          "creating",
			stateDeleteErr:          errors.New("sqlite failed"),
			wantCode:                apperr.CodeScenarioStoreFailed,
			wantSavedStates:         []string{"deleting"},
			wantExternalDeleteCalls: 1,
			wantStateDeleteCalls:    1,
			wantScenarioDeleteCalls: 0,
		},
		{
			name:                    "creating状態の外部削除失敗ではdeletingを保持する",
			workspaceState:          "creating",
			workspaceDeleteErr:      errors.New("drop failed"),
			wantCode:                apperr.CodeVerificationNamespaceFailed,
			wantSavedStates:         []string{"deleting"},
			wantExternalDeleteCalls: 1,
			wantStateDeleteCalls:    0,
			wantScenarioDeleteCalls: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := verificationScenarioRepositoryStub{
				deleteFound:        true,
				workspaceFound:     true,
				workspaceState:     tt.workspaceState,
				workspaceName:      verificationWorkspaceName("profile-1", "scenario-1"),
				workspaceErr:       tt.workspaceErr,
				runBusy:            tt.runBusy,
				runBusyErr:         tt.runBusyErr,
				deleteWorkspaceErr: tt.stateDeleteErr,
			}
			if tt.saveWorkspaceErr != nil {
				repository.saveWorkspaceErrors = []error{tt.saveWorkspaceErr}
			}
			if tt.workspaceName != "" {
				repository.workspaceName = tt.workspaceName
			}
			workspace := &verificationWorkspaceStub{deleteErr: tt.workspaceDeleteErr}
			if tt.workspaceNil {
				workspace = nil
			}
			profiles := verificationScenarioProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			}
			var useCase *VerificationScenarioUseCase
			if tt.workspaceNil {
				useCase = NewVerificationScenarioUseCase(profiles, &repository)
			} else {
				useCase = NewVerificationScenarioUseCase(profiles, &repository, workspace)
			}

			removeWorkspace := !tt.keepWorkspace
			got, err := useCase.DeleteVerificationScenario(context.Background(), "scenario-1", removeWorkspace)
			if tt.wantCode != "" {
				if !apperr.IsCode(err, tt.wantCode) {
					t.Errorf("DeleteVerificationScenario() error code = %v, want %v", apperr.As(err), tt.wantCode)
				}
			} else if err != nil {
				t.Fatalf("DeleteVerificationScenario() error = %v", err)
			}
			if got != tt.wantRemoved {
				t.Errorf("DeleteVerificationScenario() = %v, want %v", got, tt.wantRemoved)
			}
			if !reflect.DeepEqual(repository.savedWorkspaceStates, tt.wantSavedStates) {
				t.Errorf("saved states = %#v, want %#v", repository.savedWorkspaceStates, tt.wantSavedStates)
			}
			workspaceDeleteCalls := 0
			if workspace != nil {
				workspaceDeleteCalls = workspace.deleteCalls
			}
			if workspaceDeleteCalls != tt.wantExternalDeleteCalls {
				t.Errorf("DeleteWorkspace() calls = %d, want %d", workspaceDeleteCalls, tt.wantExternalDeleteCalls)
			}
			if repository.deleteWorkspaceCalls != tt.wantStateDeleteCalls {
				t.Errorf("DeleteVerificationWorkspace() calls = %d, want %d", repository.deleteWorkspaceCalls, tt.wantStateDeleteCalls)
			}
			if repository.deleteCalls != tt.wantScenarioDeleteCalls {
				t.Errorf("DeleteVerificationScenario() calls = %d, want %d", repository.deleteCalls, tt.wantScenarioDeleteCalls)
			}
		})
	}
}

// 検証ワークスペース開始の補償状態検証
func TestVerificationScenarioUseCaseEnterVerificationWorkspaceKeepsCreatingState(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	tests := []struct {
		name       string
		repository verificationScenarioRepositoryStub
		wantCode   apperr.Code
		wantStates []string
		wantCreate int
	}{
		{
			name: "想定外workspace名は副作用なしで拒否する",
			repository: verificationScenarioRepositoryStub{
				found:          true,
				workspaceFound: true,
				workspaceState: "creating",
				workspaceName:  "db_checker_v_profile_scenario",
			},
			wantCode: apperr.CodeVerificationNamespaceFailed,
		},
		{
			name: "初期状態保存に失敗した場合は外部作成しない",
			repository: verificationScenarioRepositoryStub{
				found:               true,
				saveWorkspaceErrors: []error{errors.New("sqlite failed")},
			},
			wantCode:   apperr.CodeScenarioStoreFailed,
			wantStates: []string{"creating"},
		},
		{
			name: "作成後の状態保存失敗ではcreatingを残す",
			repository: verificationScenarioRepositoryStub{
				found: true,
				saveWorkspaceErrors: []error{
					nil,
					errors.New("sqlite failed"),
				},
			},
			wantCode: apperr.CodeScenarioStoreFailed,
			wantStates: []string{
				"creating",
				"test",
			},
			wantCreate: 1,
		},
		{
			name: "creating状態から再試行して復旧する",
			repository: verificationScenarioRepositoryStub{
				found:          true,
				workspaceFound: true,
				workspaceState: "creating",
				workspaceName:  verificationWorkspaceName("profile-1", "scenario-1"),
			},
			wantStates: []string{"test"},
			wantCreate: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := tt.repository
			workspace := &verificationWorkspaceStub{}
			useCase := NewVerificationScenarioUseCase(verificationScenarioProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			}, &repository, workspace)
			_, err := useCase.EnterVerificationWorkspace(context.Background(), "scenario-1")
			if tt.wantCode != "" {
				if !apperr.IsCode(err, tt.wantCode) {
					t.Errorf("EnterVerificationWorkspace() error = %v, want code %q", err, tt.wantCode)
				}
			} else if err != nil {
				t.Fatalf("EnterVerificationWorkspace() error = %v", err)
			}
			if !reflect.DeepEqual(repository.savedWorkspaceStates, tt.wantStates) {
				t.Errorf("saved states = %#v, want %#v", repository.savedWorkspaceStates, tt.wantStates)
			}
			if workspace.createCalls != tt.wantCreate {
				t.Errorf("CreateWorkspace() calls = %d, want %d", workspace.createCalls, tt.wantCreate)
			}
		})
	}
}

// 検証先内部名の衝突回避検証
func TestVerificationWorkspaceName(t *testing.T) {
	tests := []struct {
		name       string
		profileID  string
		scenarioID string
		wantName   string
	}{
		{
			name:       "同じIDの組合せは同じ名前になる",
			profileID:  "profile-123456789012-a",
			scenarioID: "scenario-123456789012-a",
			wantName:   "db_checker_v_1316d63feae08ab6f190d7e63c33449d9f0209cee3d9212d",
		},
		{
			name:       "先頭12文字が同じでも別シナリオは別名になる",
			profileID:  "profile-123456789012-a",
			scenarioID: "scenario-123456789012-b",
			wantName:   "db_checker_v_68cf3ef972343d6e508f4d9693f2b08d7ebfd7cc5bc3bef3",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := verificationWorkspaceName(tt.profileID, tt.scenarioID); got != tt.wantName {
				t.Errorf("verificationWorkspaceName() = %q, want %q", got, tt.wantName)
			}
		})
	}
}

// ワークスペース状態非対応リポジトリ
type verificationScenarioRepositoryWithoutWorkspaceState struct{}

// シナリオ作成再現
func (verificationScenarioRepositoryWithoutWorkspaceState) CreateVerificationScenario(context.Context, string, domain.VerificationScenario) error {
	return nil
}

// シナリオ一覧取得再現
func (verificationScenarioRepositoryWithoutWorkspaceState) ListVerificationScenarios(context.Context, string) ([]domain.VerificationScenarioSummary, error) {
	return nil, nil
}

// 検証実行履歴一覧取得再現
func (verificationScenarioRepositoryWithoutWorkspaceState) ListVerificationRuns(context.Context, string, string) ([]domain.VerificationRunSummary, error) {
	return nil, nil
}

// シナリオ詳細取得再現
func (verificationScenarioRepositoryWithoutWorkspaceState) GetVerificationScenario(context.Context, string, string) (domain.VerificationScenario, bool, error) {
	return domain.VerificationScenario{}, false, nil
}

// シナリオ更新再現
func (verificationScenarioRepositoryWithoutWorkspaceState) UpdateVerificationScenario(context.Context, string, domain.VerificationScenario) (bool, error) {
	return false, nil
}

// シナリオ削除再現
func (verificationScenarioRepositoryWithoutWorkspaceState) DeleteVerificationScenario(context.Context, string, string, bool) (bool, bool, bool, error) {
	return false, false, false, nil
}

// ワークスペース終了ユースケース検証
func TestVerificationScenarioUseCaseExitVerificationWorkspace(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "127.0.0.1", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	tests := []struct {
		name                   string
		repository             verificationScenarioRepositoryStub
		profilesErr            error
		activeID               *string
		withoutStates          bool
		wantCode               apperr.Code
		wantStates             []string
		wantDeleteCurrentCalls int
	}{
		{
			name:        "プロファイル読込失敗",
			profilesErr: errors.New("profiles failed"),
		},
		{
			name:     "アクティブプロファイルなし",
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name:          "状態リポジトリ未対応",
			activeID:      stringPointer(profile.ID),
			withoutStates: true,
			wantCode:      apperr.CodeScenarioStoreFailed,
		},
		{
			name:     "現在ワークスペース取得失敗",
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				currentErr: errors.New("sqlite failed"),
			},
			wantCode: apperr.CodeScenarioStoreFailed,
		},
		{
			name:     "現在ワークスペース未設定は通常モードを返す",
			activeID: stringPointer(profile.ID),
		},
		{
			name:     "ワークスペース取得失敗",
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				currentScenarioID: "scenario-1",
				currentFound:      true,
				workspaceErr:      errors.New("sqlite failed"),
			},
			wantCode: apperr.CodeScenarioStoreFailed,
		},
		{
			name:     "現在ワークスペースなしは通常モードを返す",
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				currentScenarioID: "scenario-1",
				currentFound:      true,
			},
			wantDeleteCurrentCalls: 1,
		},
		{
			name:     "inactiveの現在ワークスペースを復旧削除して通常モードを返す",
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				currentScenarioID: "scenario-1",
				currentFound:      true,
				workspaceFound:    true,
				workspaceState:    "inactive",
			},
			wantDeleteCurrentCalls: 1,
		},
		{
			name:     "inactiveの現在ワークスペース復旧削除失敗",
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				currentScenarioID: "scenario-1",
				currentFound:      true,
				workspaceFound:    true,
				workspaceState:    "inactive",
				deleteCurrentErr:  errors.New("sqlite failed"),
			},
			wantCode:               apperr.CodeScenarioStoreFailed,
			wantDeleteCurrentCalls: 1,
		},
		{
			name:     "想定外状態は通常モードを返す",
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				currentScenarioID: "scenario-1",
				currentFound:      true,
				workspaceFound:    true,
				workspaceState:    "creating",
			},
		},
		{
			name:     "実行状態取得失敗",
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				currentScenarioID: "scenario-1",
				currentFound:      true,
				workspaceFound:    true,
				workspaceState:    "test",
				runBusyErr:        errors.New("sqlite failed"),
			},
			wantCode: apperr.CodeScenarioStoreFailed,
		},
		{
			name:     "実行中",
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				currentScenarioID: "scenario-1",
				currentFound:      true,
				workspaceFound:    true,
				workspaceState:    "test",
				runBusy:           true,
			},
			wantCode: apperr.CodeScenarioBusy,
		},
		{
			name:     "状態保存失敗",
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				currentScenarioID:   "scenario-1",
				currentFound:        true,
				workspaceFound:      true,
				workspaceState:      "test",
				saveWorkspaceErrors: []error{errors.New("sqlite failed")},
			},
			wantCode:   apperr.CodeScenarioStoreFailed,
			wantStates: []string{"inactive"},
		},
		{
			name:     "現在ワークスペース削除失敗",
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				currentScenarioID: "scenario-1",
				currentFound:      true,
				workspaceFound:    true,
				workspaceState:    "test",
				deleteCurrentErr:  errors.New("sqlite failed"),
			},
			wantCode:               apperr.CodeScenarioStoreFailed,
			wantStates:             []string{"inactive"},
			wantDeleteCurrentCalls: 1,
		},
		{
			name:     "終了成功",
			activeID: stringPointer(profile.ID),
			repository: verificationScenarioRepositoryStub{
				currentScenarioID: "scenario-1",
				currentFound:      true,
				workspaceFound:    true,
				workspaceState:    "test",
			},
			wantStates:             []string{"inactive"},
			wantDeleteCurrentCalls: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := tt.repository
			profiles := verificationScenarioProfilesStub{profiles: []domain.Profile{profile},

				activeID: tt.activeID,

				err: tt.profilesErr}
			var useCase *VerificationScenarioUseCase
			if tt.withoutStates {
				useCase = NewVerificationScenarioUseCase(profiles, verificationScenarioRepositoryWithoutWorkspaceState{})
			} else {
				useCase = NewVerificationScenarioUseCase(profiles, &repository)
			}

			workspace, err := useCase.ExitVerificationWorkspace(context.Background())
			if tt.wantCode != "" {
				if !apperr.IsCode(err, tt.wantCode) {
					t.Errorf("ExitVerificationWorkspace() error = %v, want code %q", err, tt.wantCode)
				}
			} else if tt.profilesErr != nil {
				if !errors.Is(err, tt.profilesErr) {
					t.Errorf("ExitVerificationWorkspace() error = %v, want wrapped %v", err, tt.profilesErr)
				}
			} else if err != nil {
				t.Fatalf("ExitVerificationWorkspace() error = %v", err)
			} else if !reflect.DeepEqual(workspace, domain.VerificationWorkspace{Mode: "normal"}) {
				t.Errorf("ExitVerificationWorkspace() = %#v, want normal workspace", workspace)
			}
			if !reflect.DeepEqual(repository.savedWorkspaceStates, tt.wantStates) {
				t.Errorf("saved states = %#v, want %#v", repository.savedWorkspaceStates, tt.wantStates)
			}
			if repository.deleteCurrentCalls != tt.wantDeleteCurrentCalls {
				t.Errorf("DeleteCurrentVerificationWorkspace() calls = %d, want %d", repository.deleteCurrentCalls, tt.wantDeleteCurrentCalls)
			}
		})
	}
}

// 実行状態遷移判定検証
func TestIsAllowedVerificationRunTransition(t *testing.T) {
	tests := []struct {
		name    string
		current string
		next    string
		want    bool
	}{
		{name: "preparedからrunning",

			current: "prepared",

			next: "running",

			want: true},

		{name: "preparedからcanceling",

			current: "prepared",

			next: "canceling",

			want: true},

		{name: "preparedからcanceled",

			current: "prepared",

			next: "canceled",

			want: true},

		{name: "preparedから成功は不可",

			current: "prepared",

			next: "succeeded"},

		{name: "runningからcanceling",

			current: "running",

			next: "canceling",

			want: true},

		{name: "runningから成功",

			current: "running",

			next: "succeeded",

			want: true},

		{name: "runningから失敗",

			current: "running",

			next: "failed",

			want: true},

		{name: "runningからcanceledは不可",

			current: "running",

			next: "canceled"},

		{name: "cancelingからcanceled",

			current: "canceling",

			next: "canceled",

			want: true},

		{name: "cancelingから失敗",

			current: "canceling",

			next: "failed",

			want: true},

		{name: "cancelingから成功は不可",

			current: "canceling",

			next: "succeeded"},

		{name: "不明状態は不可",

			current: "succeeded",

			next: "running"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isAllowedVerificationRunTransition(tt.current, tt.next); got != tt.want {
				t.Errorf("isAllowedVerificationRunTransition() = %v, want %v", got, tt.want)
			}
		})
	}
}

// ワークスペース開始の境界条件検証
func TestVerificationScenarioUseCaseEnterVerificationWorkspaceBoundaries(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "127.0.0.1", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	tests := []struct {
		name          string
		repository    verificationScenarioRepositoryStub
		profiles      []domain.Profile
		activeID      *string
		profilesErr   error
		withoutStates bool
		workspaceNil  bool
		createErr     error
		wantCode      apperr.Code
		wantName      string
		wantStates    []string
	}{
		{name: "プロファイル読込失敗",

			profilesErr: errors.New("profiles failed")},

		{name: "アクティブプロファイルなし",

			profiles: []domain.Profile{profile},

			wantCode: apperr.CodeProfileNotFound},

		{name: "アクティブプロファイル不一致",

			profiles: []domain.Profile{profile},

			activeID: stringPointer("other"),

			wantCode: apperr.CodeProfileNotFound},

		{name: "外部workspace未注入",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			workspaceNil: true,

			wantCode: apperr.CodeVerificationNamespaceFailed},

		{name: "状態リポジトリ未対応",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			withoutStates: true,

			wantCode: apperr.CodeScenarioStoreFailed},

		{name: "シナリオ取得失敗",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{getErr: errors.New("sqlite failed")},

			wantCode: apperr.CodeScenarioStoreFailed},

		{name: "シナリオなし",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			wantCode: apperr.CodeScenarioNotFound},

		{name: "workspace取得失敗",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true,

				workspaceErr: errors.New("sqlite failed")},

			wantCode: apperr.CodeScenarioStoreFailed},

		{name: "active状態は拒否",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true,

				workspaceFound: true,

				workspaceState: "active",

				workspaceName: verificationWorkspaceName(profile.ID, "scenario-1")},

			wantCode: apperr.CodeScenarioBusy},

		{name: "test状態は拒否",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true,

				workspaceFound: true,

				workspaceState: "test",

				workspaceName: verificationWorkspaceName(profile.ID, "scenario-1")},

			wantCode: apperr.CodeScenarioBusy},

		{name: "現在の同一シナリオは冪等に開始する",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true,

				currentScenarioID: "scenario-1",

				currentFound: true,

				workspaceFound: true,

				workspaceState: "test",

				workspaceName: verificationWorkspaceName(profile.ID, "scenario-1")},

			wantName: verificationWorkspaceName(profile.ID, "scenario-1")},

		{name: "別シナリオの実行中runがあれば切替を拒否",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true,

				currentScenarioID: "scenario-2",

				currentFound: true,

				runBusy: true},

			wantCode: apperr.CodeScenarioBusy},

		{name: "現在ワークスペース取得失敗を分類する",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true,

				currentErr: errors.New("sqlite failed")},

			wantCode: apperr.CodeScenarioStoreFailed},

		{name: "別シナリオの実行状態取得失敗を分類する",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true,

				currentScenarioID: "scenario-2",

				currentFound: true,

				runBusyErr: errors.New("sqlite failed")},

			wantCode: apperr.CodeScenarioStoreFailed},

		{name: "別シナリオを停止して切り替える",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true,

				currentScenarioID: "scenario-2",

				currentFound: true,

				workspaces: map[string]verificationWorkspaceState{
					"scenario-2": {
						state: "test",
						name:  verificationWorkspaceName(profile.ID, "scenario-2"),
						found: true,
					},
				}},

			wantName: verificationWorkspaceName(profile.ID, "scenario-1"),

			wantStates: []string{"inactive",

				"creating",

				"test"}},

		{name: "別シナリオのworkspace取得失敗を分類する",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true,

				currentScenarioID: "scenario-2",

				currentFound: true,

				workspaces: map[string]verificationWorkspaceState{
					"scenario-2": {
						err: errors.New("sqlite failed"),
					},
				}},

			wantCode: apperr.CodeScenarioStoreFailed},

		{name: "別シナリオ停止の状態保存失敗を分類する",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true,

				currentScenarioID: "scenario-2",

				currentFound: true,

				saveWorkspaceErrors: []error{errors.New("sqlite failed")},

				workspaces: map[string]verificationWorkspaceState{
					"scenario-2": {
						state: "test",
						name:  verificationWorkspaceName(profile.ID, "scenario-2"),
						found: true,
					},
				}},

			wantCode: apperr.CodeScenarioStoreFailed,

			wantStates: []string{"inactive"}},

		{name: "別シナリオのcurrent削除失敗を分類する",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true,

				currentScenarioID: "scenario-2",

				currentFound: true,

				deleteCurrentErr: errors.New("sqlite failed")},

			wantCode: apperr.CodeScenarioStoreFailed},

		{name: "current保存失敗を分類する",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true,

				saveCurrentErr: errors.New("sqlite failed")},

			wantCode: apperr.CodeScenarioStoreFailed,

			wantStates: []string{"creating",

				"test"}},

		{name: "deleting状態は拒否",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true,

				workspaceFound: true,

				workspaceState: "deleting",

				workspaceName: verificationWorkspaceName(profile.ID, "scenario-1")},

			wantCode: apperr.CodeScenarioBusy},

		{name: "初回作成失敗ではcreatingを残す",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true},

			createErr: errors.New("create failed"),

			wantCode: apperr.CodeVerificationNamespaceFailed,

			wantStates: []string{"creating"}},

		{name: "inactive状態の復帰保存失敗では外部作成しない",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true,

				workspaceFound: true,

				workspaceState: "inactive",

				workspaceName: verificationWorkspaceName(profile.ID, "scenario-1"),

				saveWorkspaceErrors: []error{errors.New("sqlite failed")}},

			wantCode: apperr.CodeScenarioStoreFailed,

			wantStates: []string{"test"}},

		{name: "inactiveから開始",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true,

				workspaceFound: true,

				workspaceState: "inactive",

				workspaceName: verificationWorkspaceName(profile.ID, "scenario-1")},

			wantName: verificationWorkspaceName(profile.ID, "scenario-1"),

			wantStates: []string{"test"}},

		{name: "初回開始",

			profiles: []domain.Profile{profile},

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{found: true},

			wantName: verificationWorkspaceName(profile.ID, "scenario-1"),

			wantStates: []string{"creating",

				"test"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := tt.repository
			profiles := verificationScenarioProfilesStub{profiles: tt.profiles,

				activeID: tt.activeID,

				err: tt.profilesErr}
			workspace := &verificationWorkspaceStub{createErr: tt.createErr}
			var useCase *VerificationScenarioUseCase
			switch {
			case tt.withoutStates:
				useCase = NewVerificationScenarioUseCase(profiles, verificationScenarioRepositoryWithoutWorkspaceState{}, workspace)
			case tt.workspaceNil:
				useCase = NewVerificationScenarioUseCase(profiles, &repository)
			default:
				useCase = NewVerificationScenarioUseCase(profiles, &repository, workspace)
			}

			got, err := useCase.EnterVerificationWorkspace(context.Background(), "scenario-1")
			if tt.wantCode != "" {
				if !apperr.IsCode(err, tt.wantCode) {
					t.Errorf("EnterVerificationWorkspace() error = %v, want code %q", err, tt.wantCode)
				}
			} else if tt.profilesErr != nil {
				if !errors.Is(err, tt.profilesErr) {
					t.Errorf("EnterVerificationWorkspace() error = %v, want wrapped %v", err, tt.profilesErr)
				}
			} else if err != nil {
				t.Fatalf("EnterVerificationWorkspace() error = %v", err)
			}
			if got != tt.wantName {
				t.Errorf("EnterVerificationWorkspace() = %q, want %q", got, tt.wantName)
			}
			if !reflect.DeepEqual(repository.savedWorkspaceStates, tt.wantStates) {
				t.Errorf("saved states = %#v, want %#v", repository.savedWorkspaceStates, tt.wantStates)
			}
		})
	}
}

// 検証実行開始受付ユースケース検証
func TestVerificationScenarioUseCaseStartVerificationRun(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "127.0.0.1", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	tests := []struct {
		name       string
		repository verificationScenarioRepositoryStub
		scenarioID string
		wantCode   apperr.Code
		wantCalls  int
	}{
		{
			name: "現在ワークスペース取得失敗を分類する",
			repository: verificationScenarioRepositoryStub{
				found:      true,
				currentErr: errors.New("sqlite failed"),
			},
			scenarioID: "scenario-1",
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
		{
			name: "現在ワークスペース未選択を拒否する",
			repository: verificationScenarioRepositoryStub{
				found: true,
			},
			scenarioID: "scenario-1",
			wantCode:   apperr.CodeScenarioBusy,
		},
		{
			name: "別シナリオの現在ワークスペースを拒否する",
			repository: verificationScenarioRepositoryStub{
				found:             true,
				currentFound:      true,
				currentScenarioID: "scenario-2",
			},
			scenarioID: "scenario-1",
			wantCode:   apperr.CodeScenarioBusy,
		},
		{
			name: "test以外のワークスペースを拒否する",
			repository: verificationScenarioRepositoryStub{
				found:             true,
				currentFound:      true,
				currentScenarioID: "scenario-1",
				workspaceFound:    true,
				workspaceState:    "inactive",
			},
			scenarioID: "scenario-1",
			wantCode:   apperr.CodeScenarioBusy,
		},
		{
			name: "導出名と異なるtestワークスペースを拒否する",
			repository: verificationScenarioRepositoryStub{
				found:             true,
				currentFound:      true,
				currentScenarioID: "scenario-1",
				workspaceFound:    true,
				workspaceState:    "test",
				workspaceName:     "other_namespace",
			},
			scenarioID: "scenario-1",
			wantCode:   apperr.CodeVerificationNamespaceFailed,
		},
		{
			name: "実行中runを拒否する",
			repository: verificationScenarioRepositoryStub{
				found:             true,
				currentFound:      true,
				currentScenarioID: "scenario-1",
				workspaceFound:    true,
				workspaceState:    "test",
				workspaceName:     verificationWorkspaceName(profile.ID, "scenario-1"),
				runBusy:           true,
			},
			scenarioID: "scenario-1",
			wantCode:   apperr.CodeScenarioBusy,
		},
		{
			name: "実行中runの一意制約競合を使用中へ分類する",
			repository: verificationScenarioRepositoryStub{
				found:             true,
				currentFound:      true,
				currentScenarioID: "scenario-1",
				workspaceFound:    true,
				workspaceState:    "test",
				workspaceName:     verificationWorkspaceName(profile.ID, "scenario-1"),
				createRunErr:      apperr.ErrVerificationRunAlreadyActive,
			},
			scenarioID: "scenario-1",
			wantCode:   apperr.CodeScenarioBusy,
			wantCalls:  1,
		},
		{
			name: "実行状態保存失敗を保存失敗へ分類する",
			repository: verificationScenarioRepositoryStub{
				found:             true,
				currentFound:      true,
				currentScenarioID: "scenario-1",
				workspaceFound:    true,
				workspaceState:    "test",
				workspaceName:     verificationWorkspaceName(profile.ID, "scenario-1"),
				createRunErr:      errors.New("sqlite write failed"),
			},
			scenarioID: "scenario-1",
			wantCode:   apperr.CodeScenarioStoreFailed,
			wantCalls:  1,
		},
		{
			name: "新規UUIDのprepared runを作成する",
			repository: verificationScenarioRepositoryStub{
				found:             true,
				currentFound:      true,
				currentScenarioID: "scenario-1",
				workspaceFound:    true,
				workspaceState:    "test",
				workspaceName:     verificationWorkspaceName(profile.ID, "scenario-1"),
			},
			scenarioID: "scenario-1",
			wantCalls:  1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := tt.repository
			useCase := NewVerificationScenarioUseCase(
				verificationScenarioProfilesStub{
					profiles: []domain.Profile{profile},
					activeID: stringPointer(profile.ID),
				},
				&repository,
			)

			runID, err := useCase.StartVerificationRun(context.Background(), tt.scenarioID)
			if tt.wantCode != "" {
				if !apperr.IsCode(err, tt.wantCode) {
					t.Errorf("StartVerificationRun() error = %v, want code %q", err, tt.wantCode)
				}
				if runID != "" {
					t.Errorf("StartVerificationRun() runID = %q, want empty", runID)
				}
			} else if err != nil {
				t.Fatalf("StartVerificationRun() error = %v", err)
			}
			if repository.createRunCalls != tt.wantCalls {
				t.Errorf("CreateVerificationRun() calls = %d, want %d", repository.createRunCalls, tt.wantCalls)
			}
			if tt.wantCode != "" || tt.wantCalls == 0 {
				return
			}
			if _, err := uuid.Parse(runID); err != nil {
				t.Errorf("StartVerificationRun() runID = %q, want UUID: %v", runID, err)
			}
			if repository.createdRunID != runID {
				t.Errorf("CreateVerificationRun() runID = %q, want %q", repository.createdRunID, runID)
			}
		})
	}
}

// 並行開始時の実行中run一意性検証
func TestVerificationScenarioUseCaseStartVerificationRunConcurrent(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "127.0.0.1", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	scenario, err := domain.NewVerificationScenario("scenario-1", "検証", "orders", []byte(`{"id":{"kind":"sequence"}}`), nil, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("NewVerificationScenario() error = %v", err)
	}
	stateRepository := repository.NewSQLiteVerificationScenarioRepository(t.TempDir())
	ctx := context.Background()
	if err := stateRepository.Initialize(ctx); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	if err := stateRepository.CreateVerificationScenario(ctx, profile.ID, scenario); err != nil {
		t.Fatalf("CreateVerificationScenario() error = %v", err)
	}
	workspaceName := verificationWorkspaceName(profile.ID, scenario.ID)
	if err := stateRepository.SaveVerificationWorkspace(ctx, profile.ID, scenario.ID, workspaceName, "test"); err != nil {
		t.Fatalf("SaveVerificationWorkspace() error = %v", err)
	}
	if err := stateRepository.SaveCurrentVerificationWorkspace(ctx, profile.ID, scenario.ID); err != nil {
		t.Fatalf("SaveCurrentVerificationWorkspace() error = %v", err)
	}
	concurrentRepository := &synchronizedVerificationRunRepository{
		SQLiteVerificationScenarioRepository: stateRepository,
		busyChecked:                          make(chan struct{}, 2),
		releaseBusy:                          make(chan struct{}),
	}
	useCase := NewVerificationScenarioUseCase(verificationScenarioProfilesStub{
		profiles: []domain.Profile{profile},
		activeID: stringPointer(profile.ID),
	}, concurrentRepository)
	results := make(chan error, 2)
	runIDs := make(chan string, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			<-start
			runID, startErr := useCase.StartVerificationRun(ctx, scenario.ID)
			runIDs <- runID
			results <- startErr
		}()
	}
	close(start)
	for range 2 {
		<-concurrentRepository.busyChecked
	}
	close(concurrentRepository.releaseBusy)

	succeeded := 0
	busy := 0
	for range 2 {
		err := <-results
		if err == nil {
			succeeded++

			continue
		}
		if apperr.IsCode(err, apperr.CodeScenarioBusy) {
			busy++

			continue
		}
		t.Errorf("StartVerificationRun() error = %v, want nil or code %q", err, apperr.CodeScenarioBusy)
	}
	if succeeded != 1 {
		t.Errorf("successful starts = %d, want 1", succeeded)
	}
	if busy != 1 {
		t.Errorf("busy starts = %d, want 1", busy)
	}
	for range 2 {
		runID := <-runIDs
		if runID == "" {
			continue
		}
		if _, err := uuid.Parse(runID); err != nil {
			t.Errorf("StartVerificationRun() runID = %q, want UUID: %v", runID, err)
		}
	}
	_, _, found, err := stateRepository.GetActiveVerificationRun(ctx, profile.ID, scenario.ID)
	if err != nil {
		t.Fatalf("GetActiveVerificationRun() error = %v", err)
	}
	if !found {
		t.Error("GetActiveVerificationRun() found = false, want true")
	}
}

// 実行状態作成ユースケース検証
func TestVerificationScenarioUseCasePrepareVerificationRun(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "127.0.0.1", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	tests := []struct {
		name          string
		repository    verificationScenarioRepositoryStub
		profilesErr   error
		activeID      *string
		withoutStates bool
		scenarioID    string
		runID         string
		wantCode      apperr.Code
		wantCalls     int
	}{
		{name: "プロファイル読込失敗",

			profilesErr: errors.New("profiles failed")},

		{name: "アクティブプロファイルなし",

			wantCode: apperr.CodeProfileNotFound},

		{name: "状態リポジトリ未対応",

			activeID: stringPointer(profile.ID),

			withoutStates: true,

			wantCode: apperr.CodeScenarioStoreFailed},

		{name: "シナリオIDなし",

			activeID: stringPointer(profile.ID),

			wantCode: apperr.CodeValidationFailed},

		{name: "runIDなし",

			activeID: stringPointer(profile.ID),

			scenarioID: "scenario-1",

			wantCode: apperr.CodeValidationFailed},

		{name: "シナリオ取得失敗",

			activeID: stringPointer(profile.ID),

			scenarioID: "scenario-1",

			runID: "run-1",

			repository: verificationScenarioRepositoryStub{getErr: errors.New("sqlite failed")},

			wantCode: apperr.CodeScenarioStoreFailed},

		{name: "シナリオなし",

			activeID: stringPointer(profile.ID),

			scenarioID: "scenario-1",

			runID: "run-1",

			wantCode: apperr.CodeScenarioNotFound},

		{name: "workspace取得失敗",

			activeID: stringPointer(profile.ID),

			scenarioID: "scenario-1",

			runID: "run-1",

			repository: verificationScenarioRepositoryStub{found: true,

				workspaceErr: errors.New("sqlite failed")},

			wantCode: apperr.CodeScenarioStoreFailed},

		{name: "workspace未開始",

			activeID: stringPointer(profile.ID),

			scenarioID: "scenario-1",

			runID: "run-1",

			repository: verificationScenarioRepositoryStub{found: true},

			wantCode: apperr.CodeScenarioBusy},

		{name: "workspaceがtest以外",

			activeID: stringPointer(profile.ID),

			scenarioID: "scenario-1",

			runID: "run-1",

			repository: verificationScenarioRepositoryStub{found: true,

				workspaceFound: true,

				workspaceState: "inactive"},

			wantCode: apperr.CodeScenarioBusy},

		{name: "run取得失敗",

			activeID: stringPointer(profile.ID),

			scenarioID: "scenario-1",

			runID: "run-1",

			repository: verificationScenarioRepositoryStub{found: true,

				workspaceFound: true,

				workspaceState: "test",

				runErr: errors.New("sqlite failed")},

			wantCode: apperr.CodeScenarioStoreFailed},

		{name: "run重複",

			activeID: stringPointer(profile.ID),

			scenarioID: "scenario-1",

			runID: "run-1",

			repository: verificationScenarioRepositoryStub{found: true,

				workspaceFound: true,

				workspaceState: "test",

				runFound: true},

			wantCode: apperr.CodeValidationFailed},

		{name: "run保存失敗",

			activeID: stringPointer(profile.ID),

			scenarioID: "scenario-1",

			runID: "run-1",

			repository: verificationScenarioRepositoryStub{found: true,

				workspaceFound: true,

				workspaceState: "test",

				createRunErr: errors.New("sqlite failed")},

			wantCode: apperr.CodeScenarioStoreFailed,

			wantCalls: 1},

		{name: "実行中runがあれば作成を拒否",

			activeID: stringPointer(profile.ID),

			scenarioID: "scenario-1",

			runID: "run-1",

			repository: verificationScenarioRepositoryStub{found: true,

				workspaceFound: true,

				workspaceState: "test",

				runBusy: true},

			wantCode: apperr.CodeScenarioBusy},

		{name: "実行中run判定失敗を分類する",

			activeID: stringPointer(profile.ID),

			scenarioID: "scenario-1",

			runID: "run-1",

			repository: verificationScenarioRepositoryStub{found: true,

				workspaceFound: true,

				workspaceState: "test",

				runBusyErr: errors.New("sqlite failed")},

			wantCode: apperr.CodeScenarioStoreFailed},

		{name: "run作成",

			activeID: stringPointer(profile.ID),

			scenarioID: "scenario-1",

			runID: "run-1",

			repository: verificationScenarioRepositoryStub{found: true,

				workspaceFound: true,

				workspaceState: "test"},

			wantCalls: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := tt.repository
			profiles := verificationScenarioProfilesStub{profiles: []domain.Profile{profile},

				activeID: tt.activeID,

				err: tt.profilesErr}
			var useCase *VerificationScenarioUseCase
			if tt.withoutStates {
				useCase = NewVerificationScenarioUseCase(profiles, verificationScenarioRepositoryWithoutWorkspaceState{})
			} else {
				useCase = NewVerificationScenarioUseCase(profiles, &repository)
			}
			err := useCase.PrepareVerificationRun(context.Background(), tt.scenarioID, tt.runID)
			if tt.wantCode != "" {
				if !apperr.IsCode(err, tt.wantCode) {
					t.Errorf("PrepareVerificationRun() error = %v, want code %q", err, tt.wantCode)
				}
			} else if tt.profilesErr != nil {
				if !errors.Is(err, tt.profilesErr) {
					t.Errorf("PrepareVerificationRun() error = %v, want wrapped %v", err, tt.profilesErr)
				}
			} else if err != nil {
				t.Fatalf("PrepareVerificationRun() error = %v", err)
			}
			if repository.createRunCalls != tt.wantCalls {
				t.Errorf("CreateVerificationRun() calls = %d, want %d", repository.createRunCalls, tt.wantCalls)
			}
		})
	}
}

// 実行状態更新ユースケース検証
func TestVerificationScenarioUseCaseUpdateVerificationRunState(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "127.0.0.1", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	tests := []struct {
		name          string
		repository    verificationScenarioRepositoryStub
		profilesErr   error
		activeID      *string
		withoutStates bool
		state         string
		wantCode      apperr.Code
		wantCalls     int
	}{
		{name: "不正な遷移先",

			state: "unknown",

			wantCode: apperr.CodeValidationFailed},

		{name: "プロファイル読込失敗",

			state: "running",

			profilesErr: errors.New("profiles failed")},

		{name: "アクティブプロファイルなし",

			state: "running",

			wantCode: apperr.CodeProfileNotFound},

		{name: "状態リポジトリ未対応",

			state: "running",

			activeID: stringPointer(profile.ID),

			withoutStates: true,

			wantCode: apperr.CodeScenarioStoreFailed},

		{name: "run取得失敗",

			state: "running",

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{runErr: errors.New("sqlite failed")},

			wantCode: apperr.CodeScenarioStoreFailed},

		{name: "runなし",

			state: "running",

			activeID: stringPointer(profile.ID),

			wantCode: apperr.CodeScenarioNotFound},

		{name: "不許可遷移",

			state: "succeeded",

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{runFound: true,

				runState: "prepared"},

			wantCode: apperr.CodeValidationFailed},

		{name: "更新失敗",

			state: "running",

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{runFound: true,

				runState: "prepared",

				updateRunErr: errors.New("sqlite failed")},

			wantCode: apperr.CodeScenarioStoreFailed,

			wantCalls: 1},

		{name: "更新競合でrunなし",

			state: "running",

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{runFound: true,

				runState: "prepared"},

			wantCode: apperr.CodeScenarioNotFound,

			wantCalls: 1},

		{name: "preparedからrunning",

			state: "running",

			activeID: stringPointer(profile.ID),

			repository: verificationScenarioRepositoryStub{runFound: true,

				runState: "prepared",

				updateRunFound: true},

			wantCalls: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := tt.repository
			profiles := verificationScenarioProfilesStub{profiles: []domain.Profile{profile},

				activeID: tt.activeID,

				err: tt.profilesErr}
			var useCase *VerificationScenarioUseCase
			if tt.withoutStates {
				useCase = NewVerificationScenarioUseCase(profiles, verificationScenarioRepositoryWithoutWorkspaceState{})
			} else {
				useCase = NewVerificationScenarioUseCase(profiles, &repository)
			}
			err := useCase.UpdateVerificationRunState(context.Background(), "run-1", tt.state)
			if tt.wantCode != "" {
				if !apperr.IsCode(err, tt.wantCode) {
					t.Errorf("UpdateVerificationRunState() error = %v, want code %q", err, tt.wantCode)
				}
			} else if tt.profilesErr != nil {
				if !errors.Is(err, tt.profilesErr) {
					t.Errorf("UpdateVerificationRunState() error = %v, want wrapped %v", err, tt.profilesErr)
				}
			} else if err != nil {
				t.Fatalf("UpdateVerificationRunState() error = %v", err)
			}
			if repository.updateRunCalls != tt.wantCalls {
				t.Errorf("UpdateVerificationRunState() calls = %d, want %d", repository.updateRunCalls, tt.wantCalls)
			}
		})
	}
}

// 検証実行中断受付ユースケース検証
func TestVerificationScenarioUseCaseCancelVerificationRun(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "127.0.0.1", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	tests := []struct {
		name          string
		repository    verificationScenarioRepositoryStub
		profilesErr   error
		activeID      *string
		withoutStates bool
		runID         string
		wantCode      apperr.Code
		wantCalls     int
	}{
		{
			name:        "プロファイル読込失敗を返す",
			profilesErr: errors.New("profiles failed"),
			runID:       "run-1",
		},
		{
			name:     "アクティブプロファイルなしを安全な失敗で返す",
			runID:    "run-1",
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name:          "状態リポジトリ未対応を安全な失敗で返す",
			activeID:      stringPointer(profile.ID),
			withoutStates: true,
			runID:         "run-1",
			wantCode:      apperr.CodeScenarioStoreFailed,
		},
		{
			name: "run取得失敗を安全な失敗で返す",
			repository: verificationScenarioRepositoryStub{
				runErr: errors.New("sqlite failed"),
			},
			activeID: stringPointer(profile.ID),
			runID:    "run-1",
			wantCode: apperr.CodeScenarioStoreFailed,
		},
		{
			name:     "runID未指定を安全な失敗で返す",
			activeID: stringPointer(profile.ID),
			wantCode: apperr.CodeScenarioNotFound,
		},
		{
			name: "preparedを中断受付へ遷移する",
			repository: verificationScenarioRepositoryStub{
				runFound:       true,
				runState:       "prepared",
				cancelRunFound: true,
			},
			activeID:  stringPointer(profile.ID),
			runID:     "run-1",
			wantCalls: 1,
		},
		{
			name: "runningを中断受付へ遷移する",
			repository: verificationScenarioRepositoryStub{
				runFound:       true,
				runState:       "running",
				cancelRunFound: true,
			},
			activeID:  stringPointer(profile.ID),
			runID:     "run-1",
			wantCalls: 1,
		},
		{
			name: "cancelingは再受付しない",
			repository: verificationScenarioRepositoryStub{
				runFound: true,
				runState: "canceling",
			},
			activeID: stringPointer(profile.ID),
			runID:    "run-1",
			wantCode: apperr.CodeValidationFailed,
		},
		{
			name: "完了済みrunは再受付しない",
			repository: verificationScenarioRepositoryStub{
				runFound: true,
				runState: "succeeded",
			},
			activeID: stringPointer(profile.ID),
			runID:    "run-1",
			wantCode: apperr.CodeValidationFailed,
		},
		{
			name: "失敗済みrunは再受付しない",
			repository: verificationScenarioRepositoryStub{
				runFound: true,
				runState: "failed",
			},
			activeID: stringPointer(profile.ID),
			runID:    "run-1",
			wantCode: apperr.CodeValidationFailed,
		},
		{
			name: "中断済みrunは再受付しない",
			repository: verificationScenarioRepositoryStub{
				runFound: true,
				runState: "canceled",
			},
			activeID: stringPointer(profile.ID),
			runID:    "run-1",
			wantCode: apperr.CodeValidationFailed,
		},
		{
			name: "中断状態更新失敗を安全な失敗で返す",
			repository: verificationScenarioRepositoryStub{
				runFound:     true,
				runState:     "running",
				cancelRunErr: errors.New("sqlite failed"),
			},
			activeID:  stringPointer(profile.ID),
			runID:     "run-1",
			wantCode:  apperr.CodeScenarioStoreFailed,
			wantCalls: 1,
		},
		{
			name: "状態更新競合を安全な失敗で返す",
			repository: verificationScenarioRepositoryStub{
				runFound: true,
				runState: "running",
			},
			activeID:  stringPointer(profile.ID),
			runID:     "run-1",
			wantCode:  apperr.CodeValidationFailed,
			wantCalls: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := tt.repository
			profiles := verificationScenarioProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: tt.activeID,
				err:      tt.profilesErr,
			}
			var useCase *VerificationScenarioUseCase
			if tt.withoutStates {
				useCase = NewVerificationScenarioUseCase(profiles, verificationScenarioRepositoryWithoutWorkspaceState{})
			} else {
				useCase = NewVerificationScenarioUseCase(profiles, &repository)
			}

			err := useCase.CancelVerificationRun(context.Background(), tt.runID)
			if tt.wantCode != "" {
				if !apperr.IsCode(err, tt.wantCode) {
					t.Errorf("CancelVerificationRun() error = %v, want code %q", err, tt.wantCode)
				}
			} else if tt.profilesErr != nil {
				if !errors.Is(err, tt.profilesErr) {
					t.Errorf("CancelVerificationRun() error = %v, want wrapped %v", err, tt.profilesErr)
				}
			} else if err != nil {
				t.Fatalf("CancelVerificationRun() error = %v", err)
			}
			if repository.cancelRunCalls != tt.wantCalls {
				t.Errorf("CancelVerificationRun() calls = %d, want %d", repository.cancelRunCalls, tt.wantCalls)
			}
		})
	}
}

// シナリオ一覧取得検証
func TestVerificationScenarioUseCaseListVerificationScenarios(t *testing.T) {
	updatedAt := time.Date(2026, time.August, 8, 12, 0, 0, 0, time.UTC)
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	tests := []struct {
		name          string
		profiles      []domain.Profile
		activeID      *string
		profilesErr   error
		repositoryErr error
		want          []domain.VerificationScenarioSummary
		wantCode      apperr.Code
		wantProfileID string
	}{
		{
			name:          "空一覧",
			profiles:      []domain.Profile{profile},
			activeID:      stringPointer(profile.ID),
			want:          []domain.VerificationScenarioSummary{},
			wantProfileID: profile.ID,
		},
		{
			name:        "プロファイル読込失敗",
			profilesErr: errors.New("read profiles failed"),
		},
		{
			name:     "アクティブプロファイルなし",
			profiles: []domain.Profile{profile},
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name:     "アクティブプロファイル未発見",
			profiles: []domain.Profile{profile},
			activeID: stringPointer("missing"),
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name:          "ストア障害",
			profiles:      []domain.Profile{profile},
			activeID:      stringPointer(profile.ID),
			repositoryErr: errors.New("sqlite path=/private/secret"),
			wantCode:      apperr.CodeScenarioStoreFailed,
			wantProfileID: profile.ID,
		},
		{
			name:     "一覧返却",
			profiles: []domain.Profile{profile},
			activeID: stringPointer(profile.ID),
			want: []domain.VerificationScenarioSummary{{
				ID:           "scenario-1",
				Name:         "検証",
				PrimaryTable: "orders",
				UpdatedAt:    updatedAt,
			}},
			wantProfileID: profile.ID,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := &verificationScenarioRepositoryStub{
				scenarios: tt.want,
				err:       tt.repositoryErr,
			}
			profiles := verificationScenarioProfilesStub{
				profiles: tt.profiles,
				activeID: tt.activeID,
				err:      tt.profilesErr,
			}
			useCase := NewVerificationScenarioUseCase(profiles, repository)

			got, err := useCase.ListVerificationScenarios(context.Background())
			if tt.profilesErr != nil {
				if !errors.Is(err, tt.profilesErr) {
					t.Errorf("ListVerificationScenarios() error = %v, want wrapped %v", err, tt.profilesErr)
				}

				return
			}
			if tt.wantCode != "" {
				if !apperr.IsCode(err, tt.wantCode) {
					t.Errorf("ListVerificationScenarios() error code = %v, want %v", apperr.As(err), tt.wantCode)
				}

				return
			}
			if err != nil {
				t.Fatalf("ListVerificationScenarios() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ListVerificationScenarios() = %#v, want %#v", got, tt.want)
			}
			if repository.profileID != tt.wantProfileID {
				t.Errorf("ListVerificationScenarios() profile ID = %q, want %q", repository.profileID, tt.wantProfileID)
			}
		})
	}
}

// 検証実行履歴一覧取得検証
func TestVerificationScenarioUseCaseListVerificationRuns(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	tests := []struct {
		name         string
		activeID     *string
		profilesErr  error
		found        bool
		getErr       error
		listRunsErr  error
		want         []domain.VerificationRunSummary
		wantCode     apperr.Code
		wantCallRepo bool
	}{
		{
			name:         "空履歴",
			activeID:     stringPointer(profile.ID),
			found:        true,
			want:         []domain.VerificationRunSummary{},
			wantCallRepo: true,
		},
		{
			name:     "アクティブプロファイルなし",
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name:     "設定済みだが存在しないアクティブプロファイル",
			activeID: stringPointer("missing"),
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name:        "プロファイル読込障害",
			profilesErr: errors.New("read profiles failed"),
		},
		{
			name:     "シナリオ未発見",
			activeID: stringPointer(profile.ID),
			wantCode: apperr.CodeScenarioNotFound,
		},
		{
			name:     "シナリオ取得障害",
			activeID: stringPointer(profile.ID),
			getErr:   errors.New("sqlite path=/private/secret"),
			wantCode: apperr.CodeScenarioStoreFailed,
		},
		{
			name:         "履歴取得障害",
			activeID:     stringPointer(profile.ID),
			found:        true,
			listRunsErr:  errors.New("sqlite path=/private/secret"),
			wantCode:     apperr.CodeScenarioStoreFailed,
			wantCallRepo: true,
		},
		{
			name:     "履歴返却",
			activeID: stringPointer(profile.ID),
			found:    true,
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
			wantCallRepo: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := &verificationScenarioRepositoryStub{
				runs:        tt.want,
				found:       tt.found,
				getErr:      tt.getErr,
				listRunsErr: tt.listRunsErr,
			}
			profiles := verificationScenarioProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: tt.activeID,
				err:      tt.profilesErr,
			}
			useCase := NewVerificationScenarioUseCase(profiles, repository)

			got, gotErr := useCase.ListVerificationRuns(context.Background(), "scenario-1")
			if tt.profilesErr != nil {
				if !errors.Is(gotErr, tt.profilesErr) {
					t.Errorf("ListVerificationRuns() error = %v, want wrapped %v", gotErr, tt.profilesErr)
				}

				return
			}
			if tt.wantCode != "" {
				if !apperr.IsCode(gotErr, tt.wantCode) {
					t.Errorf("ListVerificationRuns() error code = %v, want %v", apperr.As(gotErr), tt.wantCode)
				}
				if tt.wantCode == apperr.CodeProfileNotFound && (repository.getScenarioCalls != 0 || repository.listRunsCalls != 0) {
					t.Errorf("ListVerificationRuns() repository calls = (GetVerificationScenario: %d, ListVerificationRuns: %d), want both 0", repository.getScenarioCalls, repository.listRunsCalls)
				}

				return
			}
			if gotErr != nil {
				t.Fatalf("ListVerificationRuns() error = %v", gotErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ListVerificationRuns() = %#v, want %#v", got, tt.want)
			}
			if tt.wantCallRepo && (repository.profileID != profile.ID || repository.runScenarioID != "scenario-1") {
				t.Errorf("ListVerificationRuns() repository arguments = (%q, %q), want (%q, %q)", repository.profileID, repository.runScenarioID, profile.ID, "scenario-1")
			}
		})
	}
}

// 検証実行詳細取得検証
func TestVerificationScenarioUseCaseGetVerificationRun(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	wantRun := domain.VerificationRun{
		RunID:         "run-1",
		ScenarioID:    "scenario-1",
		State:         "succeeded",
		PhaseCounts:   []domain.VerificationRunPhaseCount{},
		Measurements:  []domain.VerificationRunMeasurement{},
		Observations:  []domain.VerificationRunObservation{},
		PlanSummaries: []domain.VerificationRunPlanSummary{},
	}
	tests := []struct {
		name          string
		activeID      *string
		run           domain.VerificationRun
		found         bool
		repository    error
		profilesErr   error
		withoutResult bool
		wantCode      apperr.Code
	}{
		{
			name:     "アクティブプロファイルの詳細を返す",
			activeID: stringPointer(profile.ID),
			run:      wantRun,
			found:    true,
		},
		{
			name:     "アクティブプロファイルなし",
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name:        "プロファイル読込障害を返す",
			profilesErr: errors.New("load profiles failed"),
		},
		{
			name:          "結果取得未対応を安全に変換する",
			activeID:      stringPointer(profile.ID),
			withoutResult: true,
			wantCode:      apperr.CodeScenarioStoreFailed,
		},
		{
			name:     "他プロファイルのrunを未発見として扱う",
			activeID: stringPointer(profile.ID),
			wantCode: apperr.CodeScenarioNotFound,
		},
		{
			name:       "リポジトリ障害を安全に変換する",
			activeID:   stringPointer(profile.ID),
			repository: errors.New("dsn=file:/private/secret password=secret"),
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := &verificationScenarioRepositoryStub{
				runDetail:      tt.run,
				runDetailFound: tt.found,
				runDetailErr:   tt.repository,
			}
			profiles := verificationScenarioProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: tt.activeID,
				err:      tt.profilesErr,
			}
			var useCase *VerificationScenarioUseCase
			if tt.withoutResult {
				useCase = NewVerificationScenarioUseCase(profiles, verificationScenarioRepositoryWithoutWorkspaceState{})
			} else {
				useCase = NewVerificationScenarioUseCase(profiles, repository)
			}

			got, gotErr := useCase.GetVerificationRun(context.Background(), "run-1")
			if tt.wantCode != "" {
				if !apperr.IsCode(gotErr, tt.wantCode) {
					t.Errorf("GetVerificationRun() error code = %v, want %v", apperr.As(gotErr), tt.wantCode)
				}

				return
			}
			if tt.profilesErr != nil {
				if !errors.Is(gotErr, tt.profilesErr) {
					t.Errorf("GetVerificationRun() error = %v, want wrapped %v", gotErr, tt.profilesErr)
				}

				return
			}
			if gotErr != nil {
				t.Fatalf("GetVerificationRun() error = %v", gotErr)
			}
			if !reflect.DeepEqual(got, wantRun) {
				t.Errorf("GetVerificationRun() = %#v, want %#v", got, wantRun)
			}
			if repository.profileID != profile.ID {
				t.Errorf("GetVerificationRun() profile ID = %q, want %q", repository.profileID, profile.ID)
			}
		})
	}
}

// 検証実行比較取得検証
func TestVerificationScenarioUseCaseCompareVerificationRuns(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	base := domain.VerificationRun{
		RunID:      "run-base",
		ScenarioID: "scenario-1",
	}
	comparison := domain.VerificationRun{
		RunID:      "run-comparison",
		ScenarioID: "scenario-1",
	}
	tests := []struct {
		name            string
		baseRunID       string
		comparisonRunID string
		activeID        *string
		profilesErr     error
		withoutResult   bool
		runDetails      map[string]verificationRunDetail
		wantCode        apperr.Code
		wantComparison  domain.VerificationRunComparison
	}{
		{
			name:            "同一シナリオの比較を返す",
			baseRunID:       base.RunID,
			comparisonRunID: comparison.RunID,
			activeID:        stringPointer(profile.ID),
			runDetails: map[string]verificationRunDetail{
				base.RunID: {
					run:   base,
					found: true,
				},
				comparison.RunID: {
					run:   comparison,
					found: true,
				},
			},
			wantComparison: domain.VerificationRunComparison{
				Base: domain.VerificationRunComparisonValue{
					RunID:        base.RunID,
					Observations: []domain.VerificationRunObservation{},
				},
				Comparison: domain.VerificationRunComparisonValue{
					RunID:        comparison.RunID,
					Observations: []domain.VerificationRunObservation{},
				},
				Difference: domain.VerificationRunComparisonDifference{},
			},
		},
		{
			name:            "空の基準run IDを拒否する",
			comparisonRunID: comparison.RunID,
			wantCode:        apperr.CodeValidationFailed,
		},
		{
			name:      "空の比較run IDを拒否する",
			baseRunID: base.RunID,
			wantCode:  apperr.CodeValidationFailed,
		},
		{
			name:            "同じrun IDを拒否する",
			baseRunID:       base.RunID,
			comparisonRunID: base.RunID,
			wantCode:        apperr.CodeValidationFailed,
		},
		{
			name:            "アクティブプロファイルなしを拒否する",
			baseRunID:       base.RunID,
			comparisonRunID: comparison.RunID,
			wantCode:        apperr.CodeProfileNotFound,
		},
		{
			name:            "プロファイル読込障害を返す",
			baseRunID:       base.RunID,
			comparisonRunID: comparison.RunID,
			profilesErr:     errors.New("load profiles failed"),
		},
		{
			name:            "結果取得未対応を安全に変換する",
			baseRunID:       base.RunID,
			comparisonRunID: comparison.RunID,
			activeID:        stringPointer(profile.ID),
			withoutResult:   true,
			wantCode:        apperr.CodeScenarioStoreFailed,
		},
		{
			name:            "未発見のrunを安全に変換する",
			baseRunID:       base.RunID,
			comparisonRunID: comparison.RunID,
			activeID:        stringPointer(profile.ID),
			wantCode:        apperr.CodeScenarioNotFound,
		},
		{
			name:            "基準runの取得障害を安全に変換する",
			baseRunID:       base.RunID,
			comparisonRunID: comparison.RunID,
			activeID:        stringPointer(profile.ID),
			runDetails: map[string]verificationRunDetail{
				base.RunID: {
					err: errors.New("dsn=file:/private/secret password=secret"),
				},
			},
			wantCode: apperr.CodeScenarioStoreFailed,
		},
		{
			name:            "比較runの取得障害を安全に変換する",
			baseRunID:       base.RunID,
			comparisonRunID: comparison.RunID,
			activeID:        stringPointer(profile.ID),
			runDetails: map[string]verificationRunDetail{
				base.RunID: {
					run:   base,
					found: true,
				},
				comparison.RunID: {
					err: errors.New("dsn=file:/private/secret password=secret"),
				},
			},
			wantCode: apperr.CodeScenarioStoreFailed,
		},
		{
			name:            "比較runの未発見を安全に変換する",
			baseRunID:       base.RunID,
			comparisonRunID: comparison.RunID,
			activeID:        stringPointer(profile.ID),
			runDetails: map[string]verificationRunDetail{
				base.RunID: {
					run:   base,
					found: true,
				},
			},
			wantCode: apperr.CodeScenarioNotFound,
		},
		{
			name:            "別シナリオを拒否する",
			baseRunID:       base.RunID,
			comparisonRunID: comparison.RunID,
			activeID:        stringPointer(profile.ID),
			runDetails: map[string]verificationRunDetail{
				base.RunID: {
					run:   base,
					found: true,
				},
				comparison.RunID: {
					run: domain.VerificationRun{
						RunID:      comparison.RunID,
						ScenarioID: "scenario-2",
					},
					found: true,
				},
			},
			wantCode: apperr.CodeValidationFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := &verificationScenarioRepositoryStub{runDetails: tt.runDetails}
			profiles := verificationScenarioProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: tt.activeID,
				err:      tt.profilesErr,
			}
			var useCase *VerificationScenarioUseCase
			if tt.withoutResult {
				useCase = NewVerificationScenarioUseCase(profiles, verificationScenarioRepositoryWithoutWorkspaceState{})
			} else {
				useCase = NewVerificationScenarioUseCase(profiles, repository)
			}

			got, gotErr := useCase.CompareVerificationRuns(context.Background(), tt.baseRunID, tt.comparisonRunID)
			if tt.wantCode != "" {
				if !apperr.IsCode(gotErr, tt.wantCode) {
					t.Errorf("CompareVerificationRuns() error code = %v, want %v", apperr.As(gotErr), tt.wantCode)
				}

				return
			}
			if tt.profilesErr != nil {
				if !errors.Is(gotErr, tt.profilesErr) {
					t.Errorf("CompareVerificationRuns() error = %v, want wrapped %v", gotErr, tt.profilesErr)
				}

				return
			}
			if gotErr != nil {
				t.Fatalf("CompareVerificationRuns() error = %v", gotErr)
			}
			if !reflect.DeepEqual(got, tt.wantComparison) {
				t.Errorf("CompareVerificationRuns() = %#v, want %#v", got, tt.wantComparison)
			}
			wantProfileIDs := []string{
				profile.ID,
				profile.ID,
			}
			if !reflect.DeepEqual(repository.runProfileIDs, wantProfileIDs) {
				t.Errorf("GetVerificationRun() profile IDs = %#v, want %#v", repository.runProfileIDs, wantProfileIDs)
			}
		})
	}
}

// 検証実行結果保存検証
func TestVerificationScenarioUseCaseSaveVerificationRunResult(t *testing.T) {
	profile, err := domain.NewProfile("profile-1", "Local", domain.DBTypeMySQL, "localhost", 3306, "app", "", "user")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	validRun := domain.VerificationRun{
		RunID:      "run-1",
		ScenarioID: "scenario-1",
	}
	tests := []struct {
		name          string
		activeID      *string
		run           domain.VerificationRun
		saved         bool
		profilesErr   error
		repository    error
		withoutResult bool
		wantCode      apperr.Code
		wantSaveCall  bool
	}{
		{
			name:     "アクティブプロファイルなし",
			run:      validRun,
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name:        "プロファイル読込障害を返す",
			run:         validRun,
			profilesErr: errors.New("load profiles failed"),
		},
		{
			name:     "run IDなしを拒否する",
			activeID: stringPointer(profile.ID),
			run: domain.VerificationRun{
				ScenarioID: "scenario-1",
			},
			wantCode: apperr.CodeValidationFailed,
		},
		{
			name:     "シナリオIDなしを拒否する",
			activeID: stringPointer(profile.ID),
			run: domain.VerificationRun{
				RunID: "run-1",
			},
			wantCode: apperr.CodeValidationFailed,
		},
		{
			name:          "結果保存未対応を安全に変換する",
			activeID:      stringPointer(profile.ID),
			run:           validRun,
			withoutResult: true,
			wantCode:      apperr.CodeScenarioStoreFailed,
		},
		{
			name:         "run未発見を返す",
			activeID:     stringPointer(profile.ID),
			run:          validRun,
			wantCode:     apperr.CodeScenarioNotFound,
			wantSaveCall: true,
		},
		{
			name:         "リポジトリ障害を安全に変換する",
			activeID:     stringPointer(profile.ID),
			run:          validRun,
			repository:   errors.New("dsn=file:/private/secret password=secret"),
			wantCode:     apperr.CodeScenarioStoreFailed,
			wantSaveCall: true,
		},
		{
			name:         "結果を保存する",
			activeID:     stringPointer(profile.ID),
			run:          validRun,
			saved:        true,
			wantSaveCall: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := &verificationScenarioRepositoryStub{
				saveRunFound: tt.saved,
				saveRunErr:   tt.repository,
			}
			profiles := verificationScenarioProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: tt.activeID,
				err:      tt.profilesErr,
			}
			var useCase *VerificationScenarioUseCase
			if tt.withoutResult {
				useCase = NewVerificationScenarioUseCase(profiles, verificationScenarioRepositoryWithoutWorkspaceState{})
			} else {
				useCase = NewVerificationScenarioUseCase(profiles, repository)
			}

			gotErr := useCase.SaveVerificationRunResult(context.Background(), tt.run)
			if tt.profilesErr != nil {
				if !errors.Is(gotErr, tt.profilesErr) {
					t.Errorf("SaveVerificationRunResult() error = %v, want wrapped %v", gotErr, tt.profilesErr)
				}
			} else if tt.wantCode != "" {
				if !apperr.IsCode(gotErr, tt.wantCode) {
					t.Errorf("SaveVerificationRunResult() error code = %v, want %v", apperr.As(gotErr), tt.wantCode)
				}
			} else if gotErr != nil {
				t.Fatalf("SaveVerificationRunResult() error = %v", gotErr)
			}
			if gotSaveCall := repository.saveRunCalls == 1; gotSaveCall != tt.wantSaveCall {
				t.Errorf("SaveVerificationRunResult() repository called = %v, want %v", gotSaveCall, tt.wantSaveCall)
			}
			if !tt.wantSaveCall {
				return
			}
			if repository.profileID != profile.ID {
				t.Errorf("SaveVerificationRunResult() profile ID = %q, want %q", repository.profileID, profile.ID)
			}
			if !reflect.DeepEqual(repository.savedRun, tt.run) {
				t.Errorf("SaveVerificationRunResult() run = %#v, want %#v", repository.savedRun, tt.run)
			}
		})
	}
}
