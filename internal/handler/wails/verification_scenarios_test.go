package wails

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/yukihito-jokyu/DB-checker/internal/config"
	"github.com/yukihito-jokyu/DB-checker/internal/domain"
	apperr "github.com/yukihito-jokyu/DB-checker/internal/errors"
	applogger "github.com/yukihito-jokyu/DB-checker/internal/logger"
	"github.com/yukihito-jokyu/DB-checker/internal/usecase"
)

type verificationScenarioHandlerProfilesStub struct {
	profiles        []domain.Profile
	activeID        *string
	err             error
	credential      string
	credentialFound bool
	credentialErr   error
	schema          domain.Schema
	schemaErr       error
}

type verificationScenarioHandlerRepositoryStub struct {
	scenarios              []domain.VerificationScenarioSummary
	runs                   []domain.VerificationRunSummary
	scenario               domain.VerificationScenario
	found                  bool
	err                    error
	listRunsErr            error
	createErr              error
	createCalls            *int
	updateCalls            *int
	updateFound            bool
	deleteFound            bool
	deleteWorkspaceRemoved bool
	deleteBusy             bool
	deleteCalls            *int
	workspaceState         string
	workspaceName          string
	workspaceFound         bool
	workspaceErr           error
	currentScenarioID      string
	currentFound           bool
	currentErr             error
	deleteCurrentCalls     *int
	saveWorkspaceErr       error
	runScenarioID          string
	runState               string
	runFound               bool
	runErr                 error
	runDetail              domain.VerificationRun
	runDetailFound         bool
	runDetailErr           error
	runDetails             map[string]verificationScenarioHandlerRunDetail
	activeRunID            string
	activeRunState         string
	activeRunFound         bool
	activeRunErr           error
	createRunErr           error
	updateRunFound         bool
	updateRunErr           error
	runBusy                bool
	runBusyErr             error
}

type verificationScenarioHandlerWorkspaceStub struct {
	createErr error
	deleteErr error
}

type verificationScenarioHandlerExecutionStub struct{}

type verificationScenarioHandlerBlockingExecutionStub struct {
	started chan<- struct{}
	release <-chan struct{}
}

type verificationScenarioHandlerRunDetail struct {
	run   domain.VerificationRun
	found bool
	err   error
}

// 検証実行詳細取得応答検証
func TestAppHandlerGetVerificationRun(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	estimatedRows := 10
	actualRows := 12
	run := domain.VerificationRun{
		RunID:      "run-1",
		ScenarioID: "scenario-1",
		State:      "succeeded",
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
		},
	}
	tests := []struct {
		name       string
		profiles   verificationScenarioHandlerProfilesStub
		repo       verificationScenarioHandlerRepositoryStub
		useCaseNil bool
		wantCode   apperr.Code
		wantData   *VerificationRunResponse
	}{
		{
			name:       "未注入ユースケースを安全な失敗で返す",
			useCaseNil: true,
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
		{
			name: "全詳細DTOを返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			repo: verificationScenarioHandlerRepositoryStub{
				runDetail:      run,
				runDetailFound: true,
			},
			wantData: &VerificationRunResponse{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
				State:      "succeeded",
				PhaseCounts: []VerificationRunPhaseCountResponse{
					{
						Phase:     "insert",
						Completed: 3,
						Total:     4,
						Succeeded: 3,
						Failed:    1,
					},
				},
				Measurements: []VerificationRunMeasurementResponse{
					{
						Name:                "select-orders",
						ElapsedMilliseconds: 25,
						RowCount:            12,
						Failed:              false,
					},
				},
				Observations: []VerificationRunObservationResponse{
					{
						Kind:    "estimated-actual-rows",
						Message: "推定行数と実測行数が異なります",
					},
				},
				PlanSummaries: []VerificationRunPlanSummaryResponse{
					{
						Operation:     "select-orders",
						NodeType:      "index scan",
						EstimatedRows: &estimatedRows,
						ActualRows:    &actualRows,
						UsesIndex:     true,
					},
				},
			},
		},
		{
			name:     "アクティブプロファイルなしを安全な失敗で返す",
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name: "未発見を安全な失敗で返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			wantCode: apperr.CodeScenarioNotFound,
		},
		{
			name: "リポジトリ障害を機密情報なしで返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			repo: verificationScenarioHandlerRepositoryStub{
				runDetailErr: errors.New("dsn=file:/private/secret password=secret"),
			},
			wantCode: apperr.CodeScenarioStoreFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			var scenarioUseCase *usecase.VerificationScenarioUseCase
			if !tt.useCaseNil {
				scenarioUseCase = usecase.NewVerificationScenarioUseCase(tt.profiles, tt.repo)
			}
			handler := NewAppHandler(
				applogger.NewWithWriter(&logs, slog.LevelDebug),
				config.NewStore(t.TempDir()),
				nil,
				scenarioUseCase,
			)

			got := handler.GetVerificationRun("run-1")
			if tt.wantCode != "" {
				if got.Data != nil {
					t.Errorf("GetVerificationRun() Data = %#v, want nil", got.Data)
				}
				if got.Error == nil {
					t.Fatal("GetVerificationRun() Error = nil, want error response")
				}
				if got.Error.Code != string(tt.wantCode) {
					t.Errorf("GetVerificationRun() Error.Code = %q, want %q", got.Error.Code, tt.wantCode)
				}
				if strings.Contains(got.Error.Message, "secret") || strings.Contains(logs.String(), "secret") {
					t.Errorf("GetVerificationRun() secret exposure = response %q, logs %q", got.Error.Message, logs.String())
				}

				return
			}
			if got.Error != nil {
				t.Fatalf("GetVerificationRun() Error = %#v, want nil", got.Error)
			}
			if !reflect.DeepEqual(got.Data, tt.wantData) {
				t.Errorf("GetVerificationRun() Data = %#v, want %#v", got.Data, tt.wantData)
			}
		})
	}
}

// 検証実行比較応答検証
func TestAppHandlerCompareVerificationRuns(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	throughput := 100.0
	differenceThroughput := 0.0
	tests := []struct {
		name           string
		request        CompareVerificationRunsRequest
		useCaseNil     bool
		repository     verificationScenarioHandlerRepositoryStub
		wantCode       apperr.Code
		wantData       *VerificationRunComparisonResponse
		sensitiveTexts []string
	}{
		{
			name: "未注入ユースケースを安全な失敗で返す",
			request: CompareVerificationRunsRequest{
				BaseRunID:       "run-base",
				ComparisonRunID: "run-comparison",
			},
			useCaseNil: true,
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
		{
			name: "比較DTOを返す",
			request: CompareVerificationRunsRequest{
				BaseRunID:       "run-base",
				ComparisonRunID: "run-comparison",
			},
			repository: verificationScenarioHandlerRepositoryStub{
				runDetails: map[string]verificationScenarioHandlerRunDetail{
					"run-base": {
						run: domain.VerificationRun{
							RunID:      "run-base",
							ScenarioID: "scenario-1",
							PhaseCounts: []domain.VerificationRunPhaseCount{
								{
									Phase:     "insert",
									Succeeded: 1,
								},
							},
							Measurements: []domain.VerificationRunMeasurement{
								{
									ElapsedMilliseconds: 10,
								},
							},
							Observations: []domain.VerificationRunObservation{
								{
									Kind:    "base",
									Message: "基準の観測",
								},
							},
						},
						found: true,
					},
					"run-comparison": {
						run: domain.VerificationRun{
							RunID:      "run-comparison",
							ScenarioID: "scenario-1",
							PhaseCounts: []domain.VerificationRunPhaseCount{
								{
									Phase:     "insert",
									Succeeded: 2,
								},
							},
							Measurements: []domain.VerificationRunMeasurement{
								{
									ElapsedMilliseconds: 20,
								},
							},
						},
						found: true,
					},
				},
			},
			wantData: &VerificationRunComparisonResponse{
				Base: VerificationRunComparisonValueResponse{
					RunID:               "run-base",
					InsertedRows:        1,
					ElapsedMilliseconds: 10,
					Throughput:          &throughput,
					Observations: []VerificationRunObservationResponse{
						{
							Kind:    "base",
							Message: "基準の観測",
						},
					},
				},
				Comparison: VerificationRunComparisonValueResponse{
					RunID:               "run-comparison",
					InsertedRows:        2,
					ElapsedMilliseconds: 20,
					Throughput:          &throughput,
					Observations:        []VerificationRunObservationResponse{},
				},
				Difference: VerificationRunComparisonDifferenceResponse{
					InsertedRows:        1,
					ElapsedMilliseconds: 10,
					Throughput:          &differenceThroughput,
				},
			},
		},
		{
			name: "不正な入力を安全な失敗で返す",
			request: CompareVerificationRunsRequest{
				BaseRunID:       "run-1",
				ComparisonRunID: "run-1",
			},
			wantCode: apperr.CodeValidationFailed,
		},
		{
			name: "別シナリオを安全な失敗で返す",
			request: CompareVerificationRunsRequest{
				BaseRunID:       "run-base",
				ComparisonRunID: "run-comparison",
			},
			repository: verificationScenarioHandlerRepositoryStub{
				runDetails: map[string]verificationScenarioHandlerRunDetail{
					"run-base": {
						run: domain.VerificationRun{
							RunID:      "run-base",
							ScenarioID: "scenario-1",
						},
						found: true,
					},
					"run-comparison": {
						run: domain.VerificationRun{
							RunID:      "run-comparison",
							ScenarioID: "scenario-2",
						},
						found: true,
					},
				},
			},
			wantCode: apperr.CodeValidationFailed,
		},
		{
			name: "リポジトリ障害の機密情報を応答とログへ出さない",
			request: CompareVerificationRunsRequest{
				BaseRunID:       "run-base",
				ComparisonRunID: "run-comparison",
			},
			repository: verificationScenarioHandlerRepositoryStub{
				runDetails: map[string]verificationScenarioHandlerRunDetail{
					"run-base": {
						run: domain.VerificationRun{
							RunID:      "run-base",
							ScenarioID: "scenario-1",
						},
						found: true,
					},
					"run-comparison": {
						err: errors.New("postgres://db-user:db-password@db.example.test:5432/verification"),
					},
				},
			},
			wantCode: apperr.CodeScenarioStoreFailed,
			sensitiveTexts: []string{
				"db-user",
				"db-password",
				"db.example.test",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			var scenarioUseCase *usecase.VerificationScenarioUseCase
			if !tt.useCaseNil {
				scenarioUseCase = usecase.NewVerificationScenarioUseCase(
					verificationScenarioHandlerProfilesStub{
						profiles: []domain.Profile{profile},
						activeID: stringPointer(profile.ID),
					},
					tt.repository,
				)
			}
			handler := NewAppHandler(
				applogger.NewWithWriter(&logs, slog.LevelDebug),
				config.NewStore(t.TempDir()),
				nil,
				scenarioUseCase,
			)

			got := handler.CompareVerificationRuns(tt.request)
			if tt.wantCode != "" {
				if got.Data != nil {
					t.Errorf("CompareVerificationRuns() Data = %#v, want nil", got.Data)
				}
				if got.Error == nil {
					t.Fatal("CompareVerificationRuns() Error = nil, want error response")
				}
				if got.Error.Code != string(tt.wantCode) {
					t.Errorf("CompareVerificationRuns() Error.Code = %q, want %q", got.Error.Code, tt.wantCode)
				}
				if len(tt.sensitiveTexts) > 0 && !bytes.Contains(logs.Bytes(), []byte("code="+string(tt.wantCode))) {
					t.Errorf("log = %q, want code=%s", logs.String(), tt.wantCode)
				}
				for _, sensitiveText := range tt.sensitiveTexts {
					if strings.Contains(got.Error.Message, sensitiveText) {
						t.Errorf("CompareVerificationRuns() Error.Message = %q, must not contain %q", got.Error.Message, sensitiveText)
					}
					if bytes.Contains(logs.Bytes(), []byte(sensitiveText)) {
						t.Errorf("log = %q, must not contain %q", logs.String(), sensitiveText)
					}
				}

				return
			}
			if got.Error != nil {
				t.Fatalf("CompareVerificationRuns() Error = %#v, want nil", got.Error)
			}
			if !reflect.DeepEqual(got.Data, tt.wantData) {
				t.Errorf("CompareVerificationRuns() Data = %#v, want %#v", got.Data, tt.wantData)
			}
		})
	}
}

// 検証実行プレビュー要求検証
func TestAppHandlerPreviewVerificationRunRejectsAmbiguousInput(t *testing.T) {
	handler := NewAppHandler(
		applogger.NewWithWriter(&bytes.Buffer{}, slog.LevelDebug),
		config.NewStore(t.TempDir()),
		nil,
		usecase.NewVerificationScenarioUseCaseWithPreview(verificationScenarioHandlerProfilesStub{}, verificationScenarioHandlerRepositoryStub{}, verificationScenarioHandlerProfilesStub{}),
	)

	tests := []struct {
		name    string
		request PreviewVerificationRunRequest
	}{
		{
			name:    "保存済みと下書きが未指定",
			request: PreviewVerificationRunRequest{},
		},
		{
			name: "保存済みと下書きを同時指定",
			request: PreviewVerificationRunRequest{
				ScenarioID: "scenario-1",
				Draft:      &VerificationScenarioDraftRequest{},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := handler.PreviewVerificationRun(tt.request)
			if got.Data != nil {
				t.Errorf("PreviewVerificationRun() Data = %#v, want nil", got.Data)
			}
			if got.Error == nil || got.Error.Code != string(apperr.CodeValidationFailed) {
				t.Errorf("PreviewVerificationRun() Error = %#v, want VALIDATION_FAILED", got.Error)
			}
		})
	}
}

// 検証実行プレビュー応答分岐検証
func TestAppHandlerPreviewVerificationRunBranches(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	validRequest := validCreateVerificationScenarioRequest()
	validDraft := VerificationScenarioDraftRequest(validRequest)
	validSchema := domain.Schema{Tables: []domain.Table{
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
		name       string
		useCaseNil bool
		profiles   verificationScenarioHandlerProfilesStub
		request    PreviewVerificationRunRequest
		wantCode   apperr.Code
		wantReady  bool
	}{
		{
			name:       "未注入ユースケースを安全な失敗で返す",
			useCaseNil: true,
			request:    PreviewVerificationRunRequest{Draft: &validDraft},
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
		{
			name: "主キー生成規則不足を安全な失敗で返す",
			request: PreviewVerificationRunRequest{Draft: &VerificationScenarioDraftRequest{
				Name:         createRequestWithoutPrimaryKeyGenerator().Name,
				PrimaryTable: createRequestWithoutPrimaryKeyGenerator().PrimaryTable,
				Definition:   createRequestWithoutPrimaryKeyGenerator().Definition,
			}},
			wantCode: apperr.CodePrimaryKeyRequired,
		},
		{
			name: "形式違反を安全な失敗で返す",
			request: PreviewVerificationRunRequest{Draft: &VerificationScenarioDraftRequest{
				Name:         "検証",
				PrimaryTable: "orders",
				Definition:   map[string]any{},
			}},
			wantCode: apperr.CodeValidationFailed,
		},
		{
			name: "ユースケース失敗を安全な失敗で返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{profile},
			},
			request:  PreviewVerificationRunRequest{Draft: &validDraft},
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name: "下書きプレビューをDTOで返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles:        []domain.Profile{profile},
				activeID:        stringPointer(profile.ID),
				credential:      "secret",
				credentialFound: true,
				schema:          validSchema,
			},
			request:   PreviewVerificationRunRequest{Draft: &validDraft},
			wantReady: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var scenarioUseCase *usecase.VerificationScenarioUseCase
			if !tt.useCaseNil {
				scenarioUseCase = usecase.NewVerificationScenarioUseCaseWithPreview(tt.profiles, verificationScenarioHandlerRepositoryStub{}, tt.profiles)
			}
			handler := NewAppHandler(
				applogger.NewWithWriter(&bytes.Buffer{}, slog.LevelDebug),
				config.NewStore(t.TempDir()),
				nil,
				scenarioUseCase,
			)

			got := handler.PreviewVerificationRun(tt.request)
			if tt.wantCode != "" {
				if got.Error == nil {
					t.Fatal("Error = nil, want error response")
				}
				if got.Error.Code != string(tt.wantCode) {
					t.Errorf("Error.Code = %q, want %q", got.Error.Code, tt.wantCode)
				}

				return
			}
			if got.Error != nil {
				t.Fatalf("Error = %#v, want nil", got.Error)
			}
			if got.Data == nil {
				t.Fatal("Data = nil, want preview response")
			}
			if got.Data.Ready != tt.wantReady {
				t.Errorf("Data.Ready = %v, want %v", got.Data.Ready, tt.wantReady)
			}
		})
	}
}

// 検証実行プレビュー成功DTO検証
func TestAppHandlerPreviewVerificationRunResponse(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	request := validCreateVerificationScenarioRequest()
	draft := VerificationScenarioDraftRequest(request)
	schema := domain.Schema{
		Tables: []domain.Table{
			{
				Namespace: "app",
				Name:      "customers",
				Columns: []domain.Column{{
					Name:         "id",
					DataType:     "bigint",
					IsPrimaryKey: true,
				}},
			},
			{
				Namespace: "app",
				Name:      "orders",
				Columns: []domain.Column{{
					Name:         "id",
					DataType:     "bigint",
					IsPrimaryKey: true,
				}},
			},
			{
				Namespace: "app",
				Name:      "order_items",
				Columns: []domain.Column{{
					Name:         "id",
					DataType:     "bigint",
					IsPrimaryKey: true,
				}},
			},
		},
		ForeignKeys: []domain.ForeignKey{
			{
				Name:        "orders_customer",
				FromTable:   "orders",
				FromColumns: []string{"customer_id"},
				ToTable:     "customers",
				ToColumns:   []string{"id"},
			},
			{
				Name:        "order_items_order",
				FromTable:   "order_items",
				FromColumns: []string{"order_id"},
				ToTable:     "orders",
				ToColumns:   []string{"id"},
			},
		},
	}
	tests := []struct {
		name string
		want VerificationRunPreviewResponse
	}{
		{
			name: "全フィールドをプレビューDTOへ変換する",
			want: VerificationRunPreviewResponse{
				Ready: true,
				InsertOrder: []VerificationRunPreviewTableResponse{
					{
						Name:               "customers",
						RowCount:           10,
						AutomaticallyAdded: true,
						GeneratedColumns:   []string{},
					},
					{
						Name:               "orders",
						RowCount:           10,
						AutomaticallyAdded: false,
						GeneratedColumns:   []string{"id"},
					},
					{
						Name:               "order_items",
						RowCount:           20,
						AutomaticallyAdded: false,
						GeneratedColumns:   []string{"id"},
					},
				},
				DeleteOrder: []VerificationRunPreviewTableResponse{
					{
						Name:               "order_items",
						RowCount:           20,
						AutomaticallyAdded: false,
						GeneratedColumns:   []string{"id"},
					},
					{
						Name:               "orders",
						RowCount:           10,
						AutomaticallyAdded: false,
						GeneratedColumns:   []string{"id"},
					},
					{
						Name:               "customers",
						RowCount:           10,
						AutomaticallyAdded: true,
						GeneratedColumns:   []string{},
					},
				},
				Warnings: []string{},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profiles := verificationScenarioHandlerProfilesStub{
				profiles:        []domain.Profile{profile},
				activeID:        stringPointer(profile.ID),
				credential:      "secret",
				credentialFound: true,
				schema:          schema,
			}
			handler := NewAppHandler(applogger.NewWithWriter(&bytes.Buffer{}, slog.LevelDebug), config.NewStore(t.TempDir()), nil, usecase.NewVerificationScenarioUseCaseWithPreview(profiles, verificationScenarioHandlerRepositoryStub{}, profiles))

			got := handler.PreviewVerificationRun(PreviewVerificationRunRequest{Draft: &draft})
			if got.Error != nil {
				t.Fatalf("PreviewVerificationRun() Error = %#v, want nil", got.Error)
			}
			if got.Data == nil {
				t.Fatal("PreviewVerificationRun() Data = nil, want preview")
			}
			if !reflect.DeepEqual(*got.Data, tt.want) {
				t.Errorf("PreviewVerificationRun() Data = %#v, want %#v", *got.Data, tt.want)
			}
		})
	}
}

// 機密情報を含むプレビュー障害の非公開検証
func TestAppHandlerPreviewVerificationRunDoesNotExposeSensitiveErrors(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	request := validCreateVerificationScenarioRequest()
	draft := VerificationScenarioDraftRequest(request)
	tests := []struct {
		name     string
		profiles verificationScenarioHandlerProfilesStub
		wantCode apperr.Code
	}{
		{
			name: "資格情報取得エラーを公開しない",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles:      []domain.Profile{profile},
				activeID:      stringPointer(profile.ID),
				credentialErr: errors.New("password=super-secret"),
			},
			wantCode: apperr.CodeCredentialUnavailable,
		},
		{
			name: "DB接続エラーを公開しない",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles:        []domain.Profile{profile},
				activeID:        stringPointer(profile.ID),
				credential:      "super-secret",
				credentialFound: true,
				schemaErr:       errors.New("mysql://user:super-secret@host/app"),
			},
			wantCode: apperr.CodeSchemaLoadFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			handler := NewAppHandler(applogger.NewWithWriter(&output, slog.LevelDebug), config.NewStore(t.TempDir()), nil, usecase.NewVerificationScenarioUseCaseWithPreview(tt.profiles, verificationScenarioHandlerRepositoryStub{}, tt.profiles))

			got := handler.PreviewVerificationRun(PreviewVerificationRunRequest{Draft: &draft})
			if got.Data != nil {
				t.Errorf("PreviewVerificationRun() Data = %#v, want nil", got.Data)
			}
			if got.Error == nil {
				t.Fatal("PreviewVerificationRun() Error = nil, want error response")
			}
			if got.Error.Code != string(tt.wantCode) {
				t.Errorf("Error.Code = %q, want %q", got.Error.Code, tt.wantCode)
			}
			if bytes.Contains([]byte(got.Error.Message), []byte("super-secret")) {
				t.Errorf("Error.Message = %q, must not contain sensitive detail", got.Error.Message)
			}
			if bytes.Contains(output.Bytes(), []byte("super-secret")) {
				t.Errorf("log = %q, must not contain sensitive detail", output.String())
			}
		})
	}
}

// プロファイル読込再現
func (s verificationScenarioHandlerProfilesStub) LoadProfiles() ([]domain.Profile, *string, error) {
	return s.profiles, s.activeID, s.err
}

// 資格情報取得再現
func (s verificationScenarioHandlerProfilesStub) GetCredential(string) (string, bool, error) {
	return s.credential, s.credentialFound, s.credentialErr
}

// スキーマ取得再現
func (s verificationScenarioHandlerProfilesStub) InspectSchema(context.Context, domain.Profile, string) (domain.Schema, error) {
	return s.schema, s.schemaErr
}

// 資格情報取得再現
func (verificationScenarioHandlerExecutionStub) GetCredential(string) (string, bool, error) {
	return "secret", true, nil
}

// スキーマ取得再現
func (verificationScenarioHandlerExecutionStub) InspectSchema(context.Context, domain.Profile, string) (domain.Schema, error) {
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
		ForeignKeys: []domain.ForeignKey{},
	}, nil
}

// SQL実行再現
func (verificationScenarioHandlerExecutionStub) ExecuteWorkspaceSQL(context.Context, domain.Profile, string, string, string, domain.WorkspaceSQLKind) (domain.WorkspaceSQLResult, error) {
	return domain.WorkspaceSQLResult{
		Rows: [][]any{},
	}, nil
}

// 実行計画取得再現
func (verificationScenarioHandlerExecutionStub) ExplainWorkspaceSQL(context.Context, domain.Profile, string, string, string) (string, error) {
	return `{"query_block":{"table":{"table_name":"orders"}}}`, nil
}

// 資格情報取得待機再現
func (s verificationScenarioHandlerBlockingExecutionStub) GetCredential(string) (string, bool, error) {
	s.started <- struct{}{}
	<-s.release

	return "", false, nil
}

// スキーマ取得待機再現
func (verificationScenarioHandlerBlockingExecutionStub) InspectSchema(context.Context, domain.Profile, string) (domain.Schema, error) {
	return domain.Schema{}, nil
}

// SQL実行待機再現
func (verificationScenarioHandlerBlockingExecutionStub) ExecuteWorkspaceSQL(context.Context, domain.Profile, string, string, string, domain.WorkspaceSQLKind) (domain.WorkspaceSQLResult, error) {
	return domain.WorkspaceSQLResult{}, nil
}

// 実行計画取得待機再現
func (verificationScenarioHandlerBlockingExecutionStub) ExplainWorkspaceSQL(context.Context, domain.Profile, string, string, string) (string, error) {
	return "", nil
}

// シナリオ一覧取得再現
func (s verificationScenarioHandlerRepositoryStub) ListVerificationScenarios(_ context.Context, _ string) ([]domain.VerificationScenarioSummary, error) {
	return s.scenarios, s.err
}

// 検証実行履歴一覧取得再現
func (s verificationScenarioHandlerRepositoryStub) ListVerificationRuns(context.Context, string, string) ([]domain.VerificationRunSummary, error) {
	return s.runs, s.listRunsErr
}

// シナリオ詳細取得再現
func (s verificationScenarioHandlerRepositoryStub) GetVerificationScenario(_ context.Context, _, _ string) (domain.VerificationScenario, bool, error) {
	return s.scenario, s.found, s.err
}

// シナリオ作成再現
func (s verificationScenarioHandlerRepositoryStub) CreateVerificationScenario(_ context.Context, _ string, _ domain.VerificationScenario) error {
	if s.createCalls != nil {
		*s.createCalls++
	}

	if s.createErr != nil {
		return s.createErr
	}

	return s.err
}

// シナリオ更新再現
func (s verificationScenarioHandlerRepositoryStub) UpdateVerificationScenario(_ context.Context, _ string, _ domain.VerificationScenario) (bool, error) {
	if s.updateCalls != nil {
		*s.updateCalls++
	}

	return s.updateFound, s.err
}

// シナリオ削除再現
func (s verificationScenarioHandlerRepositoryStub) DeleteVerificationScenario(_ context.Context, _, _ string, _ bool) (bool, bool, bool, error) {
	if s.deleteCalls != nil {
		*s.deleteCalls++
	}

	return s.deleteFound, s.deleteWorkspaceRemoved, s.deleteBusy, s.err
}

// ワークスペース状態取得再現
func (s verificationScenarioHandlerRepositoryStub) GetVerificationWorkspace(context.Context, string, string) (string, string, bool, error) {
	return s.workspaceState, s.workspaceName, s.workspaceFound, s.workspaceErr
}

// ワークスペース状態保存再現
func (s verificationScenarioHandlerRepositoryStub) SaveVerificationWorkspace(context.Context, string, string, string, string) error {
	return s.saveWorkspaceErr
}

// ワークスペース状態削除再現
func (verificationScenarioHandlerRepositoryStub) DeleteVerificationWorkspace(context.Context, string, string) error {
	return nil
}

// 現在のワークスペース取得再現
func (s verificationScenarioHandlerRepositoryStub) GetCurrentVerificationWorkspace(context.Context, string) (string, bool, error) {
	return s.currentScenarioID, s.currentFound, s.currentErr
}

// 現在のワークスペース保存再現
func (verificationScenarioHandlerRepositoryStub) SaveCurrentVerificationWorkspace(context.Context, string, string) error {
	return nil
}

// 現在のワークスペース削除再現
func (s verificationScenarioHandlerRepositoryStub) DeleteCurrentVerificationWorkspace(context.Context, string, string) error {
	if s.deleteCurrentCalls != nil {
		*s.deleteCurrentCalls++
	}

	return nil
}

// 実行状態作成再現
func (s verificationScenarioHandlerRepositoryStub) CreateVerificationRun(context.Context, string, string, string) error {
	return s.createRunErr
}

// 実行状態取得再現
func (s verificationScenarioHandlerRepositoryStub) GetVerificationRunState(context.Context, string, string) (string, string, bool, error) {
	return s.runScenarioID, s.runState, s.runFound, s.runErr
}

// 検証実行詳細取得再現
func (s verificationScenarioHandlerRepositoryStub) GetVerificationRun(_ context.Context, _ string, runID string) (domain.VerificationRun, bool, error) {
	if s.runDetails != nil {
		detail := s.runDetails[runID]

		return detail.run, detail.found, detail.err
	}

	return s.runDetail, s.runDetailFound, s.runDetailErr
}

// 検証実行結果保存再現
func (verificationScenarioHandlerRepositoryStub) SaveVerificationRunResult(context.Context, string, domain.VerificationRun) (bool, error) {
	return true, nil
}

// 実行終端化再現
func (s verificationScenarioHandlerRepositoryStub) FinishVerificationRun(context.Context, string, domain.VerificationRun) (string, bool, error) {
	return s.runDetail.State, s.runDetailFound, s.runDetailErr
}

// 実行中run取得再現
func (s verificationScenarioHandlerRepositoryStub) GetActiveVerificationRun(context.Context, string, string) (string, string, bool, error) {
	return s.activeRunID, s.activeRunState, s.activeRunFound, s.activeRunErr
}

// 実行状態更新再現
func (s verificationScenarioHandlerRepositoryStub) UpdateVerificationRunState(context.Context, string, string, string) (bool, error) {
	return s.updateRunFound, s.updateRunErr
}

// 実行中断状態更新再現
func (s verificationScenarioHandlerRepositoryStub) CancelVerificationRun(context.Context, string, string) (bool, error) {
	return s.updateRunFound, s.updateRunErr
}

// シナリオ使用中判定再現
func (verificationScenarioHandlerRepositoryStub) IsVerificationScenarioBusy(context.Context, string, string) (bool, error) {
	return false, nil
}

// 実行使用中判定再現
func (s verificationScenarioHandlerRepositoryStub) IsVerificationRunBusy(context.Context, string, string) (bool, error) {
	return s.runBusy, s.runBusyErr
}

// 外部ワークスペース作成再現
func (s verificationScenarioHandlerWorkspaceStub) CreateWorkspace(context.Context, domain.Profile, string) error {
	return s.createErr
}

// 外部ワークスペース削除再現
func (s verificationScenarioHandlerWorkspaceStub) DeleteWorkspace(context.Context, domain.Profile, string) error {
	return s.deleteErr
}

// 検証実行開始受付ハンドラー検証
func TestAppHandlerStartVerificationRun(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	tests := []struct {
		name          string
		useCaseNil    bool
		repository    verificationScenarioHandlerRepositoryStub
		scenarioID    string
		configureEmit bool
		wantCode      apperr.Code
		sensitive     string
	}{
		{
			name:          "未注入ユースケースを安全な失敗で返す",
			useCaseNil:    true,
			scenarioID:    "scenario-1",
			configureEmit: true,
			wantCode:      apperr.CodeScenarioStoreFailed,
		},
		{
			name:          "空のシナリオIDを安全な失敗で返す",
			scenarioID:    "",
			configureEmit: true,
			wantCode:      apperr.CodeValidationFailed,
		},
		{
			name: "testモード外を安全な失敗で返す",
			repository: verificationScenarioHandlerRepositoryStub{
				found: true,
			},
			scenarioID:    "scenario-1",
			configureEmit: true,
			wantCode:      apperr.CodeScenarioBusy,
		},
		{
			name: "現在ワークスペース取得失敗で機密情報を返さない",
			repository: verificationScenarioHandlerRepositoryStub{
				found:      true,
				currentErr: errors.New("super-secret dsn=mysql://user:password@example.test/app"),
			},
			scenarioID:    "scenario-1",
			configureEmit: true,
			wantCode:      apperr.CodeScenarioStoreFailed,
			sensitive:     "super-secret",
		},
		{
			name: "イベント未設定でもrunIDを即時返却する",
			repository: verificationScenarioHandlerRepositoryStub{
				found:             true,
				currentFound:      true,
				currentScenarioID: "scenario-1",
				workspaceFound:    true,
				workspaceState:    "test",
				workspaceName:     "db_checker_v_779652abb5a9870348734e110b77a35b34146f2a4ad409e4",
			},
			scenarioID: "scenario-1",
		},
		{
			name: "開始イベントを1回発行してrunIDを即時返却する",
			repository: verificationScenarioHandlerRepositoryStub{
				found:             true,
				currentFound:      true,
				currentScenarioID: "scenario-1",
				workspaceFound:    true,
				workspaceState:    "test",
				workspaceName:     "db_checker_v_779652abb5a9870348734e110b77a35b34146f2a4ad409e4",
			},
			scenarioID:    "scenario-1",
			configureEmit: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var scenarioUseCase *usecase.VerificationScenarioUseCase
			if !tt.useCaseNil {
				scenarioUseCase = usecase.NewVerificationScenarioUseCase(
					verificationScenarioHandlerProfilesStub{
						profiles: []domain.Profile{profile},
						activeID: stringPointer(profile.ID),
					},
					tt.repository,
				)
			}
			var output bytes.Buffer
			var eventNames []string
			var eventPayloads []VerificationRunStartedEvent
			var eventEmitter EventEmitter
			if tt.configureEmit {
				eventEmitter = func(name string, payload any) {
					eventNames = append(eventNames, name)
					event, ok := payload.(VerificationRunStartedEvent)
					if !ok {
						t.Errorf("event payload = %T, want VerificationRunStartedEvent", payload)

						return
					}
					eventPayloads = append(eventPayloads, event)
				}
			}
			handler := NewAppHandlerWithUseCases(applogger.NewWithWriter(&output, slog.LevelDebug), config.NewStore(t.TempDir()), nil, scenarioUseCase, nil, eventEmitter)

			got := handler.StartVerificationRun(tt.scenarioID)
			if tt.wantCode != "" {
				if got.Data != nil {
					t.Errorf("StartVerificationRun() Data = %#v, want nil", got.Data)
				}
				if got.Error == nil {
					t.Fatal("StartVerificationRun() Error = nil, want error response")
				}
				if got.Error.Code != string(tt.wantCode) {
					t.Errorf("Error.Code = %q, want %q", got.Error.Code, tt.wantCode)
				}
				if tt.sensitive != "" && bytes.Contains([]byte(got.Error.Message), []byte(tt.sensitive)) {
					t.Errorf("Error.Message = %q, must not contain sensitive detail", got.Error.Message)
				}
				if tt.sensitive != "" && bytes.Contains(output.Bytes(), []byte(tt.sensitive)) {
					t.Errorf("log = %q, must not contain sensitive detail", output.String())
				}
				if gotEvents := len(eventNames); gotEvents != 0 {
					t.Errorf("emitted event count = %d, want 0", gotEvents)
				}

				return
			}
			if got.Error != nil {
				t.Fatalf("StartVerificationRun() Error = %#v, want nil", got.Error)
			}
			if got.Data == nil {
				t.Fatal("StartVerificationRun() Data = nil, want run ID response")
			}
			if got.Data.RunID == "" {
				t.Error("StartVerificationRun() Data.RunID = empty, want generated run ID")
			}
			if !tt.configureEmit {
				return
			}
			if gotEvents := len(eventNames); gotEvents != 1 {
				t.Fatalf("emitted event count = %d, want 1", gotEvents)
			}
			if gotEventName := eventNames[0]; gotEventName != "verification:run:started" {
				t.Errorf("event name = %q, want %q", gotEventName, "verification:run:started")
			}
			if gotPayloads := len(eventPayloads); gotPayloads != 1 {
				t.Fatalf("event payload count = %d, want 1", gotPayloads)
			}
			wantPayload := VerificationRunStartedEvent{
				RunID:      got.Data.RunID,
				ScenarioID: tt.scenarioID,
				Phase:      "prepared",
			}
			if gotPayload := eventPayloads[0]; gotPayload != wantPayload {
				t.Errorf("event payload = %#v, want %#v", gotPayload, wantPayload)
			}
		})
	}
}

// 検証実行非同期開始ハンドラー検証
func TestAppHandlerStartVerificationRunAsyncExecution(t *testing.T) {
	tests := []struct {
		name       string
		scenarioID string
	}{
		{
			name:       "実行可能な場合は中断関数を登録して非同期実行する",
			scenarioID: "scenario-1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
			draft, err := domain.NewVerificationScenarioDraft("scenario", "orders", validCreateVerificationScenarioRequest().Definition)
			if err != nil {
				t.Fatalf("NewVerificationScenarioDraft() error = %v", err)
			}
			scenario, err := draft.NewVerificationScenario(tt.scenarioID, time.Now())
			if err != nil {
				t.Fatalf("NewVerificationScenario() error = %v", err)
			}
			started := make(chan struct{}, 1)
			release := make(chan struct{})
			t.Cleanup(func() {
				close(release)
			})
			repository := verificationScenarioHandlerRepositoryStub{
				scenario:          scenario,
				found:             true,
				currentFound:      true,
				currentScenarioID: tt.scenarioID,
				workspaceState:    "test",
				workspaceName:     "db_checker_v_779652abb5a9870348734e110b77a35b34146f2a4ad409e4",
				workspaceFound:    true,
				runDetail: domain.VerificationRun{
					State: "failed",
				},
				runDetailFound: true,
			}
			useCase := usecase.NewVerificationScenarioUseCaseWithExecution(
				verificationScenarioHandlerProfilesStub{
					profiles: []domain.Profile{profile},
					activeID: stringPointer(profile.ID),
				},
				repository,
				nil,
				verificationScenarioHandlerBlockingExecutionStub{
					started: started,
					release: release,
				},
			)
			handler := NewAppHandler(applogger.NewWithWriter(&bytes.Buffer{}, slog.LevelDebug), config.NewStore(t.TempDir()), nil, useCase)

			got := handler.StartVerificationRun(tt.scenarioID)
			if got.Error != nil {
				t.Fatalf("StartVerificationRun() Error = %#v, want nil", got.Error)
			}
			if got.Data == nil {
				t.Fatal("StartVerificationRun() Data = nil, want run ID response")
			}
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("asynchronous execution did not start")
			}

			handler.verificationRunMu.Lock()
			_, found := handler.verificationRunCancel[got.Data.RunID]
			handler.verificationRunMu.Unlock()
			if !found {
				t.Error("verification run cancel function = absent, want registered")
			}
		})
	}
}

// 検証実行進捗イベント発行検証
func TestAppHandlerEmitVerificationRunProgress(t *testing.T) {
	event := VerificationRunProgressEvent{
		RunID:      "run-1",
		ScenarioID: "scenario-1",
		Phase:      "insert",
		Completed:  3,
		Total:      5,
		Succeeded:  2,
		Failed:     1,
	}
	tests := []struct {
		name             string
		configureEmitter bool
		wantEventCount   int
	}{
		{
			name:             "進捗イベントを発行する",
			configureEmitter: true,
			wantEventCount:   1,
		},
		{
			name:           "イベント未設定でも安全に完了する",
			wantEventCount: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var eventNames []string
			var eventPayloads []VerificationRunProgressEvent
			handler := &AppHandler{}
			if tt.configureEmitter {
				handler.eventEmitter = func(name string, payload any) {
					eventNames = append(eventNames, name)
					eventPayload, ok := payload.(VerificationRunProgressEvent)
					if !ok {
						t.Errorf("event payload = %T, want VerificationRunProgressEvent", payload)

						return
					}
					eventPayloads = append(eventPayloads, eventPayload)
				}
			}

			handler.emitVerificationRunProgress(event)

			if gotEventCount := len(eventNames); gotEventCount != tt.wantEventCount {
				t.Fatalf("emitted event count = %d, want %d", gotEventCount, tt.wantEventCount)
			}
			if !tt.configureEmitter {
				return
			}
			if gotEventName := eventNames[0]; gotEventName != "verification:run:progress" {
				t.Errorf("event name = %q, want %q", gotEventName, "verification:run:progress")
			}
			if gotPayloadCount := len(eventPayloads); gotPayloadCount != 1 {
				t.Fatalf("event payload count = %d, want 1", gotPayloadCount)
			}
			if gotPayload := eventPayloads[0]; gotPayload != event {
				t.Errorf("event payload = %#v, want %#v", gotPayload, event)
			}
		})
	}
}

// 検証実行非同期処理確認
func TestAppHandlerRunVerificationScenario(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	request := validCreateVerificationScenarioRequest()
	draft, err := domain.NewVerificationScenarioDraft(request.Name, request.PrimaryTable, request.Definition)
	if err != nil {
		t.Fatalf("NewVerificationScenarioDraft() error = %v", err)
	}
	scenario, err := draft.NewVerificationScenario("scenario-1", time.Now())
	if err != nil {
		t.Fatalf("NewVerificationScenario() error = %v", err)
	}
	repository := verificationScenarioHandlerRepositoryStub{
		scenario:       scenario,
		found:          true,
		workspaceState: "test",
		workspaceName:  "verification",
		workspaceFound: true,
		runState:       "prepared",
		runFound:       true,
		updateRunFound: true,
		runDetail: domain.VerificationRun{
			State: "succeeded",
		},
		runDetailFound: true,
	}
	useCase := usecase.NewVerificationScenarioUseCaseWithExecution(
		verificationScenarioHandlerProfilesStub{
			profiles: []domain.Profile{
				profile,
			},
			activeID: stringPointer(profile.ID),
		},
		repository,
		nil,
		verificationScenarioHandlerExecutionStub{},
	)
	var names []string
	handler := NewAppHandler(applogger.NewWithWriter(&bytes.Buffer{}, slog.LevelDebug), config.NewStore(t.TempDir()), nil, useCase)
	handler.eventEmitter = func(name string, _ any) {
		names = append(names, name)
	}
	handler.verificationRunCancel["run-1"] = func() {}

	handler.runVerificationScenario(context.Background(), scenario.ID, "run-1")

	if gotNames := len(names); gotNames == 0 {
		t.Fatal("emitted event count = 0, want progress and terminal events")
	}
	if gotEventName := names[0]; gotEventName != "verification:run:progress" {
		t.Errorf("first event = %q, want %q", gotEventName, "verification:run:progress")
	}
	if gotEventName := names[len(names)-1]; gotEventName != "verification:run:completed" {
		t.Errorf("terminal event = %q, want %q", gotEventName, "verification:run:completed")
	}
	if _, found := handler.verificationRunCancel["run-1"]; found {
		t.Error("verification run cancel function remains, want removed")
	}
}

// 検証実行終端イベント発行検証
func TestAppHandlerEmitVerificationRunTerminal(t *testing.T) {
	tests := []struct {
		name           string
		run            domain.VerificationRun
		err            error
		wantEventName  string
		wantEventCount int
	}{
		{
			name: "保存済み成功結果を終端イベントとして発行する",
			run: domain.VerificationRun{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
				State:      "succeeded",
			},
			wantEventName:  "verification:run:completed",
			wantEventCount: 1,
		},
		{
			name:           "終端化失敗時は終端イベントを発行しない",
			err:            errors.New("terminal persistence failed"),
			wantEventCount: 0,
		},
		{
			name: "保存済み失敗結果を安全な失敗イベントとして発行する",
			run: domain.VerificationRun{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
				State:      "failed",
			},
			err:            errors.New("postgres://user:password@localhost:5432/app: execution failed"),
			wantEventName:  "verification:run:failed",
			wantEventCount: 1,
		},
		{
			name: "手動中断で保存された中断結果を終端イベントとして発行する",
			run: domain.VerificationRun{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
				State:      "canceled",
			},
			wantEventName:  "verification:run:canceled",
			wantEventCount: 1,
		},
		{
			name: "timeoutで保存された中断結果を終端イベントとして発行する",
			run: domain.VerificationRun{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
				State:      "canceled",
			},
			wantEventName:  "verification:run:canceled",
			wantEventCount: 1,
		},
		{
			name: "未知の終端結果は状態付きイベントとして発行する",
			run: domain.VerificationRun{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
				State:      "unknown",
			},
			wantEventName:  "verification:run:unknown",
			wantEventCount: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var eventNames []string
			var completedEventPayloads []VerificationRunCompletedEvent
			var failedEventPayloads []VerificationRunFailedEvent
			var canceledEventPayloads []VerificationRunCanceledEvent
			var terminalEventPayloads []VerificationRunTerminalEvent
			handler := NewAppHandler(applogger.NewWithWriter(&bytes.Buffer{}, slog.LevelDebug), config.NewStore(t.TempDir()), nil)
			handler.eventEmitter = func(name string, payload any) {
				eventNames = append(eventNames, name)
				if event, ok := payload.(VerificationRunCompletedEvent); ok {
					completedEventPayloads = append(completedEventPayloads, event)

					return
				}
				switch event := payload.(type) {
				case VerificationRunFailedEvent:
					failedEventPayloads = append(failedEventPayloads, event)
				case VerificationRunCanceledEvent:
					canceledEventPayloads = append(canceledEventPayloads, event)
				case VerificationRunTerminalEvent:
					terminalEventPayloads = append(terminalEventPayloads, event)
				default:
					t.Errorf("event payload = %T, want VerificationRunFailedEvent, VerificationRunCanceledEvent, or VerificationRunTerminalEvent", payload)
				}
			}

			handler.emitVerificationRunTerminal(tt.run, tt.err)

			if gotEventCount := len(eventNames); gotEventCount != tt.wantEventCount {
				t.Fatalf("emitted event count = %d, want %d", gotEventCount, tt.wantEventCount)
			}
			if tt.wantEventCount == 0 {
				return
			}
			if gotEventName := eventNames[0]; gotEventName != tt.wantEventName {
				t.Errorf("event name = %q, want %q", gotEventName, tt.wantEventName)
			}
			if tt.run.State == "succeeded" {
				if gotPayloadCount := len(completedEventPayloads); gotPayloadCount != 1 {
					t.Fatalf("completed event payload count = %d, want 1", gotPayloadCount)
				}
				wantPayload := VerificationRunCompletedEvent{
					RunID:      "run-1",
					ScenarioID: "scenario-1",
				}
				if gotPayload := completedEventPayloads[0]; gotPayload != wantPayload {
					t.Errorf("completed event payload = %#v, want %#v", gotPayload, wantPayload)
				}
				payloadJSON, err := json.Marshal(completedEventPayloads[0])
				if err != nil {
					t.Fatalf("json.Marshal(completed event payload) error = %v", err)
				}
				var gotPayloadMap map[string]any
				if err := json.Unmarshal(payloadJSON, &gotPayloadMap); err != nil {
					t.Fatalf("json.Unmarshal(completed event payload) error = %v", err)
				}
				wantPayloadMap := map[string]any{
					"runId":      "run-1",
					"scenarioId": "scenario-1",
				}
				if !reflect.DeepEqual(gotPayloadMap, wantPayloadMap) {
					t.Errorf("completed event JSON payload = %#v, want %#v", gotPayloadMap, wantPayloadMap)
				}

				return
			}
			if tt.run.State == "canceled" {
				if gotPayloadCount := len(canceledEventPayloads); gotPayloadCount != 1 {
					t.Fatalf("canceled event payload count = %d, want 1", gotPayloadCount)
				}
				wantPayload := VerificationRunCanceledEvent{
					RunID:      "run-1",
					ScenarioID: "scenario-1",
				}
				if gotPayload := canceledEventPayloads[0]; gotPayload != wantPayload {
					t.Errorf("canceled event payload = %#v, want %#v", gotPayload, wantPayload)
				}
				payloadJSON, err := json.Marshal(canceledEventPayloads[0])
				if err != nil {
					t.Fatalf("json.Marshal(canceled event payload) error = %v", err)
				}
				var gotPayloadMap map[string]any
				if err := json.Unmarshal(payloadJSON, &gotPayloadMap); err != nil {
					t.Fatalf("json.Unmarshal(canceled event payload) error = %v", err)
				}
				wantPayloadMap := map[string]any{
					"runId":      "run-1",
					"scenarioId": "scenario-1",
				}
				if !reflect.DeepEqual(gotPayloadMap, wantPayloadMap) {
					t.Errorf("canceled event JSON payload = %#v, want %#v", gotPayloadMap, wantPayloadMap)
				}

				return
			}
			if tt.run.State != "failed" {
				if gotPayloadCount := len(terminalEventPayloads); gotPayloadCount != 1 {
					t.Fatalf("terminal event payload count = %d, want 1", gotPayloadCount)
				}
				wantPayload := VerificationRunTerminalEvent{
					RunID:      "run-1",
					ScenarioID: "scenario-1",
					State:      tt.run.State,
				}
				if gotPayload := terminalEventPayloads[0]; gotPayload != wantPayload {
					t.Errorf("terminal event payload = %#v, want %#v", gotPayload, wantPayload)
				}

				return
			}
			if gotPayloadCount := len(failedEventPayloads); gotPayloadCount != 1 {
				t.Fatalf("failed event payload count = %d, want 1", gotPayloadCount)
			}
			wantPayload := VerificationRunFailedEvent{
				RunID:      "run-1",
				ScenarioID: "scenario-1",
				Error: VerificationRunFailedEventError{
					Code:    string(apperr.CodeVerificationRunFailed),
					Message: verificationRunFailedEventMessage,
				},
			}
			if gotPayload := failedEventPayloads[0]; gotPayload != wantPayload {
				t.Errorf("failed event payload = %#v, want %#v", gotPayload, wantPayload)
			}
			payloadJSON, err := json.Marshal(failedEventPayloads[0])
			if err != nil {
				t.Fatalf("json.Marshal(failed event payload) error = %v", err)
			}
			var gotPayloadMap map[string]any
			if err := json.Unmarshal(payloadJSON, &gotPayloadMap); err != nil {
				t.Fatalf("json.Unmarshal(failed event payload) error = %v", err)
			}
			wantPayloadMap := map[string]any{
				"runId":      "run-1",
				"scenarioId": "scenario-1",
				"error": map[string]any{
					"code":    string(apperr.CodeVerificationRunFailed),
					"message": verificationRunFailedEventMessage,
				},
			}
			if !reflect.DeepEqual(gotPayloadMap, wantPayloadMap) {
				t.Errorf("failed event JSON payload = %#v, want %#v", gotPayloadMap, wantPayloadMap)
			}
			if strings.Contains(string(payloadJSON), "postgres://user:password@localhost:5432/app") {
				t.Errorf("failed event JSON payload contains sensitive error = %s", payloadJSON)
			}
		})
	}
}

// 検証実行中断受付ハンドラー検証
func TestAppHandlerCancelVerificationRun(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	tests := []struct {
		name       string
		useCaseNil bool
		repository verificationScenarioHandlerRepositoryStub
		runID      string
		wantCode   apperr.Code
		sensitive  string
		cancelFunc bool
	}{
		{
			name:       "未注入ユースケースを安全な失敗で返す",
			useCaseNil: true,
			runID:      "run-1",
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
		{
			name:     "runなしを安全な失敗で返す",
			runID:    "run-1",
			wantCode: apperr.CodeScenarioNotFound,
		},
		{
			name: "保存失敗で機密情報を返さない",
			repository: verificationScenarioHandlerRepositoryStub{
				runFound:     true,
				runState:     "running",
				updateRunErr: errors.New("super-secret dsn=mysql://user:password@example.test/app"),
			},
			runID:     "run-1",
			wantCode:  apperr.CodeScenarioStoreFailed,
			sensitive: "super-secret",
		},
		{
			name: "登録済み中断関数を実行して中断受付結果をDTOで返す",
			repository: verificationScenarioHandlerRepositoryStub{
				runFound:       true,
				runState:       "running",
				updateRunFound: true,
			},
			runID:      "run-1",
			cancelFunc: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var scenarioUseCase *usecase.VerificationScenarioUseCase
			if !tt.useCaseNil {
				scenarioUseCase = usecase.NewVerificationScenarioUseCase(
					verificationScenarioHandlerProfilesStub{
						profiles: []domain.Profile{profile},
						activeID: stringPointer(profile.ID),
					},
					tt.repository,
				)
			}

			var output bytes.Buffer
			handler := NewAppHandler(applogger.NewWithWriter(&output, slog.LevelDebug), config.NewStore(t.TempDir()), nil, scenarioUseCase)
			var canceled chan struct{}
			if tt.cancelFunc {
				canceled = make(chan struct{})
				handler.verificationRunCancel[tt.runID] = func() {
					close(canceled)
				}
			}
			got := handler.CancelVerificationRun(tt.runID)
			if tt.wantCode != "" {
				if got.Data != nil {
					t.Errorf("CancelVerificationRun() Data = %#v, want nil", got.Data)
				}
				if got.Error == nil {
					t.Fatal("CancelVerificationRun() Error = nil, want error response")
				}
				if got.Error.Code != string(tt.wantCode) {
					t.Errorf("Error.Code = %q, want %q", got.Error.Code, tt.wantCode)
				}
				if tt.sensitive != "" && bytes.Contains([]byte(got.Error.Message), []byte(tt.sensitive)) {
					t.Errorf("Error.Message = %q, must not contain sensitive detail", got.Error.Message)
				}
				if tt.sensitive != "" && bytes.Contains(output.Bytes(), []byte(tt.sensitive)) {
					t.Errorf("log = %q, must not contain sensitive detail", output.String())
				}

				return
			}
			if got.Error != nil {
				t.Fatalf("CancelVerificationRun() Error = %#v, want nil", got.Error)
			}
			if got.Data == nil {
				t.Fatal("CancelVerificationRun() Data = nil, want cancellation response")
			}
			if got.Data.RunID != tt.runID {
				t.Errorf("Data.RunID = %q, want %q", got.Data.RunID, tt.runID)
			}
			if got.Data.State != "canceling" {
				t.Errorf("Data.State = %q, want %q", got.Data.State, "canceling")
			}
			if tt.cancelFunc {
				select {
				case <-canceled:
				default:
					t.Error("registered cancel function was not called")
				}
			}
		})
	}
}

// シナリオ作成ハンドラー応答検証
func TestAppHandlerCreateVerificationScenario(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	tests := []struct {
		name            string
		useCaseNil      bool
		profiles        verificationScenarioHandlerProfilesStub
		repository      verificationScenarioHandlerRepositoryStub
		request         CreateVerificationScenarioRequest
		wantCode        apperr.Code
		wantCreateCalls int
	}{
		{
			name: "作成結果をDTOで返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			request:         validCreateVerificationScenarioRequest(),
			wantCreateCalls: 1,
		},
		{
			name:       "未注入ユースケースを安全な失敗で返す",
			useCaseNil: true,
			request:    validCreateVerificationScenarioRequest(),
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
		{
			name: "主対象の一意生成規則不足を安全な失敗で返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			request:  createRequestWithoutPrimaryKeyGenerator(),
			wantCode: apperr.CodePrimaryKeyRequired,
		},
		{
			name: "形式違反を安全な失敗で返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			request: CreateVerificationScenarioRequest{
				Name:         "検証",
				PrimaryTable: "orders",
				Definition:   map[string]any{},
			},
			wantCode: apperr.CodeValidationFailed,
		},
		{
			name:     "アクティブプロファイル不在を安全な失敗で返す",
			request:  validCreateVerificationScenarioRequest(),
			wantCode: apperr.CodeProfileNotFound,
		},
		{
			name: "保存失敗を安全な失敗で返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			repository:      verificationScenarioHandlerRepositoryStub{err: errors.New("sqlite path=/private/secret")},
			request:         validCreateVerificationScenarioRequest(),
			wantCode:        apperr.CodeScenarioStoreFailed,
			wantCreateCalls: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			var scenarioUseCase *usecase.VerificationScenarioUseCase
			createCalls := 0
			if !tt.useCaseNil {
				repository := tt.repository
				repository.createCalls = &createCalls
				scenarioUseCase = usecase.NewVerificationScenarioUseCase(tt.profiles, repository)
			}
			handler := NewAppHandler(applogger.NewWithWriter(&output, slog.LevelDebug), config.NewStore(t.TempDir()), nil, scenarioUseCase)

			got := handler.CreateVerificationScenario(tt.request)
			if tt.wantCode == "" {
				if got.Error != nil {
					t.Fatalf("CreateVerificationScenario() Error = %#v, want nil", got.Error)
				}
				if got.Data == nil {
					t.Fatal("CreateVerificationScenario() Data = nil, want non-nil")
				}
				if got.Data.ID == "" || got.Data.WorkspaceName != nil || got.Data.LatestRun != nil {
					t.Errorf("CreateVerificationScenario() Data = %#v, want generated ID and nil workspace/run", got.Data)
				}
			} else {
				if got.Data != nil {
					t.Errorf("CreateVerificationScenario() Data = %#v, want nil", got.Data)
				}
				if got.Error == nil {
					t.Fatal("CreateVerificationScenario() Error = nil, want error response")
				}
				if got.Error.Code != string(tt.wantCode) {
					t.Errorf("Error.Code = %q, want %q", got.Error.Code, tt.wantCode)
				}
				if got.Error.Message == "" || bytes.Contains([]byte(got.Error.Message), []byte("secret")) {
					t.Errorf("Error.Message = %q, want safe non-empty message", got.Error.Message)
				}
				if !bytes.Contains(output.Bytes(), []byte("code="+string(tt.wantCode))) {
					t.Errorf("log = %q, want code=%s", output.String(), tt.wantCode)
				}
				if bytes.Contains(output.Bytes(), []byte("secret")) || bytes.Contains(output.Bytes(), []byte("verification.sqlite3")) {
					t.Errorf("log = %q, must not contain sensitive details", output.String())
				}
			}
			if createCalls != tt.wantCreateCalls {
				t.Errorf("CreateVerificationScenario() repository calls = %d, want %d", createCalls, tt.wantCreateCalls)
			}
		})
	}
}

// 有効な作成要求生成
func validCreateVerificationScenarioRequest() CreateVerificationScenarioRequest {
	return CreateVerificationScenarioRequest{
		Name:         "検証",
		PrimaryTable: "orders",
		Definition: map[string]any{
			"childTables": []any{"order_items"},
			"rowCounts": map[string]any{
				"orders":      10,
				"order_items": 20,
			},
			"columnGenerators": map[string]any{
				"orders":      map[string]any{"id": map[string]any{"kind": "sequence"}},
				"order_items": map[string]any{"id": map[string]any{"kind": "uuid"}},
			},
			"sql":              []any{"SELECT * FROM orders WHERE id = ?"},
			"warmupRuns":       0,
			"iterations":       1,
			"timeLimitSeconds": 1,
		},
	}
}

// 主対象生成規則なしの作成要求生成
func createRequestWithoutPrimaryKeyGenerator() CreateVerificationScenarioRequest {
	request := validCreateVerificationScenarioRequest()
	request.Definition["columnGenerators"] = map[string]any{
		"orders":      map[string]any{"id": map[string]any{"kind": "fixed"}},
		"order_items": map[string]any{"id": map[string]any{"kind": "uuid"}},
	}

	return request
}

// 有効な更新要求生成
func validUpdateVerificationScenarioRequest() UpdateVerificationScenarioRequest {
	request := validCreateVerificationScenarioRequest()

	return UpdateVerificationScenarioRequest{
		ScenarioID:   "scenario-1",
		Name:         request.Name,
		PrimaryTable: request.PrimaryTable,
		Definition:   request.Definition,
	}
}

// 主対象生成規則なしの更新要求生成
func updateRequestWithoutPrimaryKeyGenerator() UpdateVerificationScenarioRequest {
	request := validUpdateVerificationScenarioRequest()
	request.Definition["columnGenerators"] = map[string]any{
		"orders":      map[string]any{"id": map[string]any{"kind": "fixed"}},
		"order_items": map[string]any{"id": map[string]any{"kind": "uuid"}},
	}

	return request
}

// シナリオ更新ハンドラー応答検証
func TestAppHandlerUpdateVerificationScenario(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	workspaceName := "workspace-1"
	existing := domain.VerificationScenario{
		ID:            "scenario-1",
		Name:          "更新前",
		PrimaryTable:  "orders",
		Definition:    validCreateVerificationScenarioRequest().Definition,
		WorkspaceName: &workspaceName,
		CreatedAt:     time.Date(2026, time.August, 8, 11, 0, 0, 0, time.FixedZone("JST", 9*60*60)),
		UpdatedAt:     time.Date(2026, time.August, 8, 12, 0, 0, 0, time.UTC),
	}
	tests := []struct {
		name            string
		useCaseNil      bool
		profiles        verificationScenarioHandlerProfilesStub
		repository      verificationScenarioHandlerRepositoryStub
		request         UpdateVerificationScenarioRequest
		wantCode        apperr.Code
		wantUpdateCalls int
	}{
		{
			name: "更新結果をDTOで返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			repository: verificationScenarioHandlerRepositoryStub{
				scenario:    existing,
				found:       true,
				updateFound: true,
			},
			request:         validUpdateVerificationScenarioRequest(),
			wantUpdateCalls: 1,
		},
		{
			name:       "未注入ユースケースを安全な失敗で返す",
			useCaseNil: true,
			request:    validUpdateVerificationScenarioRequest(),
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
		{
			name: "形式違反を安全な失敗で返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			request: UpdateVerificationScenarioRequest{
				ScenarioID:   "scenario-1",
				Name:         "検証",
				PrimaryTable: "orders",
				Definition:   map[string]any{},
			},
			wantCode: apperr.CodeValidationFailed,
		},
		{
			name: "主対象の一意生成規則不足を安全な失敗で返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			request:  updateRequestWithoutPrimaryKeyGenerator(),
			wantCode: apperr.CodePrimaryKeyRequired,
		},
		{
			name: "他プロファイルのシナリオを安全な失敗で返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			request:  validUpdateVerificationScenarioRequest(),
			wantCode: apperr.CodeScenarioNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			var scenarioUseCase *usecase.VerificationScenarioUseCase
			updateCalls := 0
			if !tt.useCaseNil {
				repository := tt.repository
				repository.updateCalls = &updateCalls
				scenarioUseCase = usecase.NewVerificationScenarioUseCase(tt.profiles, repository)
			}
			handler := NewAppHandler(applogger.NewWithWriter(&output, slog.LevelDebug), config.NewStore(t.TempDir()), nil, scenarioUseCase)

			got := handler.UpdateVerificationScenario(tt.request)
			if tt.wantCode == "" {
				if got.Error != nil {
					t.Fatalf("UpdateVerificationScenario() Error = %#v, want nil", got.Error)
				}
				if got.Data == nil {
					t.Fatal("UpdateVerificationScenario() Data = nil, want non-nil")
				}
				if got.Data.ID != existing.ID {
					t.Errorf("Data.ID = %q, want %q", got.Data.ID, existing.ID)
				}
				if got.Data.Name != tt.request.Name {
					t.Errorf("Data.Name = %q, want %q", got.Data.Name, tt.request.Name)
				}
				if got.Data.PrimaryTable != tt.request.PrimaryTable {
					t.Errorf("Data.PrimaryTable = %q, want %q", got.Data.PrimaryTable, tt.request.PrimaryTable)
				}
				expectedDraft, err := domain.NewVerificationScenarioDraft(tt.request.Name, tt.request.PrimaryTable, tt.request.Definition)
				if err != nil {
					t.Fatalf("NewVerificationScenarioDraft() error = %v", err)
				}
				if !reflect.DeepEqual(got.Data.Definition, expectedDraft.Definition) {
					t.Errorf("Data.Definition = %#v, want %#v", got.Data.Definition, expectedDraft.Definition)
				}
				if !reflect.DeepEqual(got.Data.WorkspaceName, existing.WorkspaceName) {
					t.Errorf("Data.WorkspaceName = %#v, want %#v", got.Data.WorkspaceName, existing.WorkspaceName)
				}
				if got.Data.CreatedAt != existing.CreatedAt.UTC().Format(time.RFC3339Nano) {
					t.Errorf("Data.CreatedAt = %q, want %q", got.Data.CreatedAt, existing.CreatedAt.UTC().Format(time.RFC3339Nano))
				}
				updatedAt, err := time.Parse(time.RFC3339Nano, got.Data.UpdatedAt)
				if err != nil {
					t.Errorf("Data.UpdatedAt = %q, want RFC3339Nano time: %v", got.Data.UpdatedAt, err)
				} else if updatedAt.Location() != time.UTC || got.Data.UpdatedAt != updatedAt.UTC().Format(time.RFC3339Nano) {
					t.Errorf("Data.UpdatedAt = %q, want UTC RFC3339Nano time", got.Data.UpdatedAt)
				}
				if got.Data.LatestRun != nil {
					t.Errorf("Data.LatestRun = %#v, want nil", got.Data.LatestRun)
				}
			} else {
				if got.Data != nil {
					t.Errorf("UpdateVerificationScenario() Data = %#v, want nil", got.Data)
				}
				if got.Error == nil {
					t.Fatal("UpdateVerificationScenario() Error = nil, want error response")
				}
				if got.Error.Code != string(tt.wantCode) {
					t.Errorf("Error.Code = %q, want %q", got.Error.Code, tt.wantCode)
				}
				if got.Error.Message == "" || bytes.Contains([]byte(got.Error.Message), []byte("secret")) {
					t.Errorf("Error.Message = %q, want safe non-empty message", got.Error.Message)
				}
				if !bytes.Contains(output.Bytes(), []byte("code="+string(tt.wantCode))) {
					t.Errorf("log = %q, want code=%s", output.String(), tt.wantCode)
				}
			}
			if bytes.Contains(output.Bytes(), []byte("secret")) || bytes.Contains(output.Bytes(), []byte("verification.sqlite3")) {
				t.Errorf("log = %q, must not contain sensitive details", output.String())
			}
			if updateCalls != tt.wantUpdateCalls {
				t.Errorf("UpdateVerificationScenario() repository calls = %d, want %d", updateCalls, tt.wantUpdateCalls)
			}
		})
	}
}

// シナリオ詳細ハンドラー応答検証
func TestAppHandlerGetVerificationScenario(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	createdAt := time.Date(2026, time.August, 8, 11, 0, 0, 0, time.FixedZone("JST", 9*60*60))
	updatedAt := time.Date(2026, time.August, 8, 12, 0, 0, 123456789, time.FixedZone("JST", 9*60*60))
	scenario, err := domain.NewVerificationScenario("scenario-1", "検証", "orders", []byte(`{"rowCounts":{"orders":10}}`), nil, createdAt, updatedAt)
	if err != nil {
		t.Fatalf("NewVerificationScenario() error = %v", err)
	}
	tests := []struct {
		name       string
		useCaseNil bool
		profiles   verificationScenarioHandlerProfilesStub
		repository verificationScenarioHandlerRepositoryStub
		wantData   VerificationScenarioResponse
		wantCode   apperr.Code
		wantLog    bool
	}{
		{
			name: "定義と時刻を含むDTOを返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID: stringPointer(profile.ID),
			},
			repository: verificationScenarioHandlerRepositoryStub{
				scenario: scenario,
				found:    true,
			},
			wantData: VerificationScenarioResponse{
				ID:           "scenario-1",
				Name:         "検証",
				PrimaryTable: "orders",
				Definition: map[string]any{
					"rowCounts": map[string]any{
						"orders": float64(10),
					},
				},
				CreatedAt: "2026-08-08T02:00:00Z",
				UpdatedAt: "2026-08-08T03:00:00.123456789Z",
			},
		},
		{
			name:       "未注入ユースケースを安全な失敗で返す",
			useCaseNil: true,
			wantCode:   apperr.CodeScenarioStoreFailed,
			wantLog:    true,
		},
		{
			name: "他プロファイルのシナリオを安全な失敗で返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID: stringPointer(profile.ID),
			},
			wantCode: apperr.CodeScenarioNotFound,
			wantLog:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			var scenarioUseCase *usecase.VerificationScenarioUseCase
			if !tt.useCaseNil {
				scenarioUseCase = usecase.NewVerificationScenarioUseCase(tt.profiles, tt.repository)
			}
			handler := NewAppHandler(applogger.NewWithWriter(&output, slog.LevelDebug), config.NewStore(t.TempDir()), nil, scenarioUseCase)

			got := handler.GetVerificationScenario("scenario-1")
			if tt.wantCode == "" {
				if got.Error != nil {
					t.Fatalf("GetVerificationScenario() Error = %#v, want nil", got.Error)
				}
				if got.Data == nil {
					t.Fatal("GetVerificationScenario() Data = nil, want non-nil")
				}
				if !reflect.DeepEqual(*got.Data, tt.wantData) {
					t.Errorf("GetVerificationScenario() Data = %#v, want %#v", *got.Data, tt.wantData)
				}

				return
			}
			if got.Data != nil {
				t.Errorf("GetVerificationScenario() Data = %#v, want nil", got.Data)
			}
			if got.Error == nil {
				t.Fatal("GetVerificationScenario() Error = nil, want error response")
			}
			if got.Error.Code != string(tt.wantCode) {
				t.Errorf("Error.Code = %q, want %q", got.Error.Code, tt.wantCode)
			}
			if got.Error.Message == "" || bytes.Contains([]byte(got.Error.Message), []byte("secret")) {
				t.Errorf("Error.Message = %q, want safe non-empty message", got.Error.Message)
			}
			if tt.wantLog && !bytes.Contains(output.Bytes(), []byte("code="+string(tt.wantCode))) {
				t.Errorf("log = %q, want code=%s", output.String(), tt.wantCode)
			}
			if bytes.Contains(output.Bytes(), []byte("secret")) || bytes.Contains(output.Bytes(), []byte("verification.sqlite3")) {
				t.Errorf("log = %q, must not contain sensitive details", output.String())
			}
		})
	}
}

// シナリオ複製ハンドラー応答検証
func TestAppHandlerDuplicateVerificationScenario(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	workspaceName := "verification_orders"
	scenario := domain.VerificationScenario{
		ID:            "scenario-1",
		Name:          "検証",
		PrimaryTable:  "orders",
		Definition:    validCreateVerificationScenarioRequest().Definition,
		WorkspaceName: &workspaceName,
		CreatedAt:     time.Date(2026, time.August, 8, 11, 0, 0, 0, time.UTC),
		UpdatedAt:     time.Date(2026, time.August, 8, 12, 0, 0, 0, time.UTC),
	}
	tests := []struct {
		name            string
		useCaseNil      bool
		profiles        verificationScenarioHandlerProfilesStub
		repository      verificationScenarioHandlerRepositoryStub
		wantCode        apperr.Code
		wantCreateCalls int
		sensitiveTexts  []string
	}{
		{
			name: "複製結果をDTOで返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID: stringPointer(profile.ID),
			},
			repository: verificationScenarioHandlerRepositoryStub{
				scenario: scenario,
				found:    true,
			},
			wantCreateCalls: 1,
		},
		{
			name:       "未注入ユースケースを安全な失敗で返す",
			useCaseNil: true,
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
		{
			name: "他プロファイルのシナリオを安全な失敗で返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID: stringPointer(profile.ID),
			},
			wantCode: apperr.CodeScenarioNotFound,
		},
		{
			name: "保存失敗時に機密情報を応答とログへ出さない",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{
					profile,
				},
				activeID: stringPointer(profile.ID),
			},
			repository: verificationScenarioHandlerRepositoryStub{
				scenario: scenario,
				found:    true,
				createErr: errors.New(
					"postgres://db-user:db-password@db.example.test:5432/verification",
				),
			},
			wantCode:        apperr.CodeScenarioStoreFailed,
			wantCreateCalls: 1,
			sensitiveTexts: []string{
				"db-user",
				"db-password",
				"db.example.test",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			createCalls := 0
			tt.repository.createCalls = &createCalls
			var scenarioUseCase *usecase.VerificationScenarioUseCase
			if !tt.useCaseNil {
				scenarioUseCase = usecase.NewVerificationScenarioUseCase(tt.profiles, tt.repository)
			}
			handler := NewAppHandler(applogger.NewWithWriter(&output, slog.LevelDebug), config.NewStore(t.TempDir()), nil, scenarioUseCase)

			got := handler.DuplicateVerificationScenario("scenario-1")
			if tt.wantCode == "" {
				if got.Error != nil {
					t.Fatalf("DuplicateVerificationScenario() Error = %#v, want nil", got.Error)
				}
				if got.Data == nil {
					t.Fatal("DuplicateVerificationScenario() Data = nil, want non-nil")
				}
				if got.Data.ID == scenario.ID || got.Data.ID == "" || got.Data.Name != scenario.Name || got.Data.WorkspaceName != nil {
					t.Errorf("DuplicateVerificationScenario() Data = %#v, want new ID, copied definition, and nil workspace", got.Data)
				}
			} else {
				if got.Data != nil {
					t.Errorf("DuplicateVerificationScenario() Data = %#v, want nil", got.Data)
				}
				if got.Error == nil {
					t.Fatal("DuplicateVerificationScenario() Error = nil, want error response")
				}
				if got.Error.Code != string(tt.wantCode) {
					t.Errorf("Error.Code = %q, want %q", got.Error.Code, tt.wantCode)
				}
				if got.Error.Message == "" || bytes.Contains([]byte(got.Error.Message), []byte("secret")) {
					t.Errorf("Error.Message = %q, want safe non-empty message", got.Error.Message)
				}
				if !bytes.Contains(output.Bytes(), []byte("code="+string(tt.wantCode))) {
					t.Errorf("log = %q, want code=%s", output.String(), tt.wantCode)
				}
				for _, sensitiveText := range tt.sensitiveTexts {
					if bytes.Contains([]byte(got.Error.Message), []byte(sensitiveText)) {
						t.Errorf("Error.Message = %q, must not contain %q", got.Error.Message, sensitiveText)
					}
					if bytes.Contains(output.Bytes(), []byte(sensitiveText)) {
						t.Errorf("log = %q, must not contain %q", output.String(), sensitiveText)
					}
				}
			}
			if createCalls != tt.wantCreateCalls {
				t.Errorf("CreateVerificationScenario() calls = %d, want %d", createCalls, tt.wantCreateCalls)
			}
		})
	}
}

// シナリオ削除ハンドラー応答検証
func TestAppHandlerDeleteVerificationScenario(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	tests := []struct {
		name       string
		useCaseNil bool
		repository verificationScenarioHandlerRepositoryStub
		wantData   *DeleteScenarioResponse
		wantCode   apperr.Code
	}{
		{
			name: "workspace削除結果を返す",
			repository: verificationScenarioHandlerRepositoryStub{
				deleteFound:            true,
				deleteWorkspaceRemoved: true,
			},
			wantData: &DeleteScenarioResponse{
				ScenarioID:       "scenario-1",
				WorkspaceRemoved: true,
			},
		},
		{
			name:       "未注入ユースケースを安全な失敗で返す",
			useCaseNil: true,
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
		{
			name: "使用中シナリオを安全な失敗で返す",
			repository: verificationScenarioHandlerRepositoryStub{
				deleteBusy: true,
			},
			wantCode: apperr.CodeScenarioBusy,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var scenarioUseCase *usecase.VerificationScenarioUseCase
			if !tt.useCaseNil {
				scenarioUseCase = usecase.NewVerificationScenarioUseCase(verificationScenarioHandlerProfilesStub{
					profiles: []domain.Profile{profile},
					activeID: stringPointer(profile.ID),
				}, tt.repository)
			}
			handler := NewAppHandler(applogger.NewWithWriter(&bytes.Buffer{}, slog.LevelDebug), config.NewStore(t.TempDir()), nil, scenarioUseCase)

			got := handler.DeleteVerificationScenario(DeleteVerificationScenarioRequest{
				ScenarioID:      "scenario-1",
				RemoveWorkspace: true,
			})
			if tt.wantCode != "" {
				if got.Data != nil {
					t.Errorf("DeleteVerificationScenario() Data = %#v, want nil", got.Data)
				}
				if got.Error == nil {
					t.Fatal("DeleteVerificationScenario() Error = nil, want error response")
				}
				if got.Error.Code != string(tt.wantCode) {
					t.Errorf("Error.Code = %q, want %q", got.Error.Code, tt.wantCode)
				}

				return
			}
			if got.Error != nil {
				t.Fatalf("DeleteVerificationScenario() Error = %#v, want nil", got.Error)
			}
			if got.Data == nil {
				t.Fatal("DeleteVerificationScenario() Data = nil, want non-nil")
			}
			if !reflect.DeepEqual(*got.Data, *tt.wantData) {
				t.Errorf("DeleteVerificationScenario() Data = %#v, want %#v", *got.Data, *tt.wantData)
			}
		})
	}
}

// ワークスペースと実行状態ハンドラー応答検証
func TestAppHandlerVerificationWorkspaceAndRunOperations(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	tests := []struct {
		name                   string
		operation              string
		useCaseNil             bool
		repository             verificationScenarioHandlerRepositoryStub
		wantCode               apperr.Code
		wantDeleteCurrentCalls int
	}{
		{
			name:      "現在ワークスペースの通常モードを返す",
			operation: "get",
			repository: verificationScenarioHandlerRepositoryStub{
				found: true,
			},
		},
		{
			name:      "現在ワークスペース取得失敗を安全に返す",
			operation: "get",
			repository: verificationScenarioHandlerRepositoryStub{
				currentErr: errors.New("sqlite failed"),
			},
			wantCode: apperr.CodeScenarioStoreFailed,
		},
		{
			name:       "現在ワークスペース取得の未注入を安全に返す",
			operation:  "get",
			useCaseNil: true,
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
		{
			name:      "ワークスペース開始成功を返す",
			operation: "enter",
			repository: verificationScenarioHandlerRepositoryStub{
				found: true,
			},
		},
		{
			name:       "ワークスペース開始の未注入を安全な失敗で返す",
			operation:  "enter",
			useCaseNil: true,
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
		{
			name:      "ワークスペース開始のユースケース失敗を安全に返す",
			operation: "enter",
			wantCode:  apperr.CodeScenarioNotFound,
		},
		{
			name:      "ワークスペース終了成功を返す",
			operation: "exit",
			repository: verificationScenarioHandlerRepositoryStub{
				currentScenarioID: "scenario-1",
				currentFound:      true,
				workspaceFound:    true,
				workspaceState:    "test",
				workspaceName:     "db_checker_v_profile_scenario",
			},
			wantDeleteCurrentCalls: 1,
		},
		{
			name:      "inactiveの現在ワークスペースを復旧削除して通常モードを返す",
			operation: "exit",
			repository: verificationScenarioHandlerRepositoryStub{
				currentScenarioID: "scenario-1",
				currentFound:      true,
				workspaceFound:    true,
				workspaceState:    "inactive",
			},
			wantDeleteCurrentCalls: 1,
		},
		{
			name:       "ワークスペース終了の未注入を安全な失敗で返す",
			operation:  "exit",
			useCaseNil: true,
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
		{
			name:      "ワークスペース終了のユースケース失敗を安全に返す",
			operation: "exit",
			repository: verificationScenarioHandlerRepositoryStub{
				currentScenarioID: "scenario-1",
				currentFound:      true,
				workspaceFound:    true,
				workspaceState:    "test",
				runBusy:           true,
			},
			wantCode: apperr.CodeScenarioBusy,
		},
		{
			name:      "実行準備成功を返す",
			operation: "prepare",
			repository: verificationScenarioHandlerRepositoryStub{
				found:          true,
				workspaceFound: true,
				workspaceState: "test",
			},
		},
		{
			name:       "実行準備の未注入を安全な失敗で返す",
			operation:  "prepare",
			useCaseNil: true,
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
		{
			name:      "実行準備のユースケース失敗を安全に返す",
			operation: "prepare",
			wantCode:  apperr.CodeScenarioNotFound,
		},
		{
			name:      "実行状態更新成功を返す",
			operation: "update",
			repository: verificationScenarioHandlerRepositoryStub{
				runScenarioID:  "scenario-1",
				runState:       "prepared",
				runFound:       true,
				updateRunFound: true,
			},
		},
		{
			name:       "実行状態更新の未注入を安全な失敗で返す",
			operation:  "update",
			useCaseNil: true,
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
		{
			name:      "実行状態更新のユースケース失敗を安全に返す",
			operation: "update",
			wantCode:  apperr.CodeScenarioNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var scenarioUseCase *usecase.VerificationScenarioUseCase
			if !tt.useCaseNil {
				deleteCurrentCalls := 0
				tt.repository.deleteCurrentCalls = &deleteCurrentCalls
				scenarioUseCase = usecase.NewVerificationScenarioUseCase(
					verificationScenarioHandlerProfilesStub{
						profiles: []domain.Profile{profile},
						activeID: stringPointer(profile.ID),
					},
					tt.repository,
					verificationScenarioHandlerWorkspaceStub{},
				)
			}
			handler := NewAppHandler(applogger.NewWithWriter(&bytes.Buffer{}, slog.LevelDebug), config.NewStore(t.TempDir()), nil, scenarioUseCase)

			var errorCode string
			var success bool
			switch tt.operation {
			case "get":
				got := handler.GetVerificationWorkspace()
				success = got.Data != nil && got.Error == nil && got.Data.Mode == "normal" && got.Data.ScenarioID == nil && got.Data.WorkspaceName == nil && got.Data.RunID == nil && got.Data.RunState == nil
				if got.Error != nil {
					errorCode = got.Error.Code
				}
			case "enter":
				got := handler.EnterVerificationWorkspace("scenario-1")
				success = got.Data != nil && got.Error == nil && got.Data.ScenarioID != nil && *got.Data.ScenarioID == "scenario-1" && got.Data.WorkspaceName != nil && *got.Data.WorkspaceName != "" && got.Data.Mode == "test"
				if got.Error != nil {
					errorCode = got.Error.Code
				}
			case "exit":
				got := handler.ExitVerificationWorkspace()
				success = got.Data != nil && got.Error == nil && got.Data.Mode == "normal" && got.Data.ScenarioID == nil && got.Data.WorkspaceName == nil && got.Data.RunID == nil && got.Data.RunState == nil
				if got.Error != nil {
					errorCode = got.Error.Code
				}
			case "prepare":
				got := handler.PrepareVerificationRun(PrepareVerificationRunRequest{
					ScenarioID: "scenario-1",
					RunID:      "run-1",
				})
				success = got.Data != nil && got.Error == nil
				if got.Error != nil {
					errorCode = got.Error.Code
				}
			case "update":
				got := handler.UpdateVerificationRunState(UpdateVerificationRunStateRequest{
					RunID: "run-1",
					State: "running",
				})
				success = got.Data != nil && got.Error == nil
				if got.Error != nil {
					errorCode = got.Error.Code
				}
			}
			if tt.wantCode != "" {
				if success {
					t.Errorf("%s handler succeeded, want error response", tt.operation)
				}
				if errorCode != string(tt.wantCode) {
					t.Errorf("Error.Code = %q, want %q", errorCode, tt.wantCode)
				}

				return
			}
			if !success {
				t.Errorf("%s handler success = %v, want true; error code = %q", tt.operation, success, errorCode)
			}
			if tt.repository.deleteCurrentCalls != nil && *tt.repository.deleteCurrentCalls != tt.wantDeleteCurrentCalls {
				t.Errorf("DeleteCurrentVerificationWorkspace() calls = %d, want %d", *tt.repository.deleteCurrentCalls, tt.wantDeleteCurrentCalls)
			}
		})
	}
}

// testモードワークスペース応答変換検証
func TestAppHandlerGetVerificationWorkspaceTransfersTestModeDTO(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	repository := verificationScenarioHandlerRepositoryStub{
		found:             true,
		currentScenarioID: "scenario-1",
		currentFound:      true,
		workspaceState:    "test",
		workspaceName:     "db_checker_v_779652abb5a9870348734e110b77a35b34146f2a4ad409e4",
		workspaceFound:    true,
		activeRunID:       "run-1",
		activeRunState:    "running",
		activeRunFound:    true,
	}
	handler := NewAppHandler(
		applogger.NewWithWriter(&bytes.Buffer{}, slog.LevelDebug),
		config.NewStore(t.TempDir()),
		nil,
		usecase.NewVerificationScenarioUseCase(
			verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			repository,
			verificationScenarioHandlerWorkspaceStub{},
		),
	)

	got := handler.GetVerificationWorkspace()
	if got.Error != nil {
		t.Fatalf("GetVerificationWorkspace() Error = %#v, want nil", got.Error)
	}
	if got.Data == nil {
		t.Fatal("GetVerificationWorkspace() Data = nil, want test workspace")
	}
	want := VerificationWorkspaceResponse{
		ScenarioID:    stringPointer("scenario-1"),
		WorkspaceName: stringPointer("db_checker_v_779652abb5a9870348734e110b77a35b34146f2a4ad409e4"),
		Mode:          "test",
		RunID:         stringPointer("run-1"),
		RunState:      stringPointer("running"),
	}
	if !reflect.DeepEqual(*got.Data, want) {
		t.Errorf("GetVerificationWorkspace() Data = %#v, want %#v", *got.Data, want)
	}
}

// シナリオ一覧ハンドラー応答検証
func TestAppHandlerListVerificationScenarios(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	updatedAt := time.Date(2026, time.August, 8, 12, 0, 0, 123456789, time.FixedZone("JST", 9*60*60))
	tests := []struct {
		name       string
		useCaseNil bool
		profiles   verificationScenarioHandlerProfilesStub
		repository verificationScenarioHandlerRepositoryStub
		wantData   []VerificationScenarioSummaryResponse
		wantCode   apperr.Code
		wantLog    bool
	}{
		{
			name: "小数秒を含むDTOを返す",
			profiles: verificationScenarioHandlerProfilesStub{
				profiles: []domain.Profile{profile},
				activeID: stringPointer(profile.ID),
			},
			repository: verificationScenarioHandlerRepositoryStub{
				scenarios: []domain.VerificationScenarioSummary{
					{
						ID:           "scenario-1",
						Name:         "検証",
						PrimaryTable: "orders",
						UpdatedAt:    updatedAt,
					},
				},
			},
			wantData: []VerificationScenarioSummaryResponse{
				{
					ID:           "scenario-1",
					Name:         "検証",
					PrimaryTable: "orders",
					UpdatedAt:    "2026-08-08T03:00:00.123456789Z",
				},
			},
		},
		{
			name:       "未注入ユースケースを安全な失敗で返す",
			useCaseNil: true,
			wantCode:   apperr.CodeScenarioStoreFailed,
			wantLog:    true,
		},
		{
			name: "プロファイル読込失敗を安全な失敗で返す",
			profiles: verificationScenarioHandlerProfilesStub{
				err: errors.New("config path=/private/secret/config.json failed"),
			},
			wantCode: apperr.CodeUnexpected,
			wantLog:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			var scenarioUseCase *usecase.VerificationScenarioUseCase
			if !tt.useCaseNil {
				scenarioUseCase = usecase.NewVerificationScenarioUseCase(tt.profiles, tt.repository)
			}
			handler := NewAppHandler(applogger.NewWithWriter(&output, slog.LevelDebug), config.NewStore(t.TempDir()), nil, scenarioUseCase)

			got := handler.ListVerificationScenarios()
			if tt.wantCode == "" {
				if got.Error != nil {
					t.Fatalf("ListVerificationScenarios() Error = %#v, want nil", got.Error)
				}
				if got.Data == nil {
					t.Fatal("ListVerificationScenarios() Data = nil, want non-nil")
				}
				if !reflect.DeepEqual(*got.Data, tt.wantData) {
					t.Errorf("ListVerificationScenarios() Data = %#v, want %#v", *got.Data, tt.wantData)
				}

				return
			}
			if got.Data != nil {
				t.Errorf("ListVerificationScenarios() Data = %#v, want nil", got.Data)
			}
			if got.Error == nil {
				t.Fatal("ListVerificationScenarios() Error = nil, want error response")
			}
			if got.Error.Code != string(tt.wantCode) {
				t.Errorf("Error.Code = %q, want %q", got.Error.Code, tt.wantCode)
			}
			if got.Error.Message == "" || bytes.Contains([]byte(got.Error.Message), []byte("secret")) {
				t.Errorf("Error.Message = %q, want safe non-empty message", got.Error.Message)
			}
			if tt.wantLog && !bytes.Contains(output.Bytes(), []byte("code="+string(tt.wantCode))) {
				t.Errorf("log = %q, want code=%s", output.String(), tt.wantCode)
			}
			if bytes.Contains(output.Bytes(), []byte("secret")) || bytes.Contains(output.Bytes(), []byte("verification.sqlite3")) {
				t.Errorf("log = %q, must not contain sensitive details", output.String())
			}
		})
	}
}

// 検証実行履歴ハンドラー応答検証
func TestAppHandlerListVerificationRuns(t *testing.T) {
	profile := newTestProfile(t, "profile-1", domain.DBTypeMySQL)
	tests := []struct {
		name       string
		useCaseNil bool
		repository verificationScenarioHandlerRepositoryStub
		scenarioID string
		wantData   []VerificationRunSummaryResponse
		wantCode   apperr.Code
	}{
		{
			name: "履歴DTOを返す",
			repository: verificationScenarioHandlerRepositoryStub{
				found: true,
				runs: []domain.VerificationRunSummary{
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
			wantData: []VerificationRunSummaryResponse{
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
			name:       "未注入ユースケース",
			useCaseNil: true,
			wantCode:   apperr.CodeScenarioStoreFailed,
		},
		{
			name: "履歴取得障害を安全な失敗で返す",
			repository: verificationScenarioHandlerRepositoryStub{
				found:       true,
				listRunsErr: errors.New("sqlite path=/private/super-secret"),
			},
			wantCode: apperr.CodeScenarioStoreFailed,
		},
		{
			name: "未発見シナリオを安全な失敗で返す",
			repository: verificationScenarioHandlerRepositoryStub{
				found: false,
			},
			scenarioID: "scenario-super-secret",
			wantCode:   apperr.CodeScenarioNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			var scenarioUseCase *usecase.VerificationScenarioUseCase
			if !tt.useCaseNil {
				profiles := verificationScenarioHandlerProfilesStub{
					profiles: []domain.Profile{profile},
					activeID: stringPointer(profile.ID),
				}
				scenarioUseCase = usecase.NewVerificationScenarioUseCase(profiles, tt.repository)
			}
			handler := NewAppHandler(applogger.NewWithWriter(&output, slog.LevelDebug), config.NewStore(t.TempDir()), nil, scenarioUseCase)

			scenarioID := tt.scenarioID
			if scenarioID == "" {
				scenarioID = "scenario-1"
			}
			got := handler.ListVerificationRuns(scenarioID)
			if tt.wantCode == "" {
				if got.Error != nil {
					t.Fatalf("ListVerificationRuns() Error = %#v, want nil", got.Error)
				}
				if got.Data == nil {
					t.Fatal("ListVerificationRuns() Data = nil, want non-nil")
				}
				if !reflect.DeepEqual(*got.Data, tt.wantData) {
					t.Errorf("ListVerificationRuns() Data = %#v, want %#v", *got.Data, tt.wantData)
				}

				return
			}
			if got.Data != nil {
				t.Errorf("ListVerificationRuns() Data = %#v, want nil", got.Data)
			}
			if got.Error == nil {
				t.Fatal("ListVerificationRuns() Error = nil, want error response")
			}
			if got.Error.Code != string(tt.wantCode) {
				t.Errorf("Error.Code = %q, want %q", got.Error.Code, tt.wantCode)
			}
			if got.Error.Message == "" {
				t.Error("Error.Message = empty, want safe non-empty message")
			}
			if !bytes.Contains(output.Bytes(), []byte("code="+string(tt.wantCode))) {
				t.Errorf("log = %q, want code=%s", output.String(), tt.wantCode)
			}
			if bytes.Contains([]byte(got.Error.Message), []byte("super-secret")) || bytes.Contains(output.Bytes(), []byte("super-secret")) {
				t.Errorf("sensitive detail leaked: response=%q log=%q", got.Error.Message, output.String())
			}
		})
	}
}
