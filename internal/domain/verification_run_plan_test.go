package domain

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

// 検証実行計画生成確認
func TestNewVerificationRunPlan(t *testing.T) {
	tests := []struct {
		name       string
		definition map[string]any
		schema     Schema
		want       VerificationRunPlan
	}{
		{
			name:       "主対象テーブルの実行計画を生成する",
			definition: validVerificationScenarioDefinition(),
			schema: Schema{Tables: []Table{
				{
					Namespace: "app",
					Name:      "orders",
					Columns: []Column{
						{
							Name:         "id",
							DataType:     "bigint",
							IsPrimaryKey: true,
						},
					},
				},
			}},
			want: VerificationRunPlan{
				InsertOrder: []VerificationRunPlanTable{
					{
						Name:     "orders",
						RowCount: 1,
						Columns: []Column{
							{
								Name:         "id",
								DataType:     "bigint",
								IsPrimaryKey: true,
							},
						},
					},
				},
				DeleteOrder: []VerificationRunPlanTable{
					{
						Name:     "orders",
						RowCount: 1,
						Columns: []Column{
							{
								Name:         "id",
								DataType:     "bigint",
								IsPrimaryKey: true,
							},
						},
					},
				},
				SQL:              []string{"SELECT 1"},
				TimeLimitSeconds: 1,
				WarmupRuns:       0,
				Iterations:       1,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			draft, err := NewVerificationScenarioDraft("検証", "orders", tt.definition)
			if err != nil {
				t.Fatalf("NewVerificationScenarioDraft() error = %v", err)
			}

			scenario, err := draft.NewVerificationScenario("scenario-1", time.Date(2026, time.August, 10, 0, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatalf("NewVerificationScenario() error = %v", err)
			}

			got, err := NewVerificationRunPlan(scenario, tt.schema)
			if err != nil {
				t.Fatalf("NewVerificationRunPlan() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("NewVerificationRunPlan() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

// 検証実行計画生成失敗確認
func TestNewVerificationRunPlanErrors(t *testing.T) {
	tests := []struct {
		name     string
		scenario VerificationScenario
		schema   Schema
		wantErr  error
	}{
		{
			name: "不正なシナリオ定義を拒否する",
			scenario: VerificationScenario{
				Name:         "検証",
				PrimaryTable: "orders",
				Definition:   map[string]any{},
			},
			wantErr: ErrInvalidVerificationScenarioDraft,
		},
		{
			name: "実行不能なスキーマを拒否する",
			scenario: VerificationScenario{
				Name:         "検証",
				PrimaryTable: "orders",
				Definition:   validVerificationScenarioDefinition(),
			},
			schema: Schema{Tables: []Table{
				{
					Namespace: "app",
					Name:      "orders",
					Columns: []Column{
						{
							Name:     "label",
							DataType: "text",
						},
					},
				},
			}},
			wantErr: ErrInvalidVerificationScenarioDraft,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewVerificationRunPlan(tt.scenario, tt.schema)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("NewVerificationRunPlan() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

// シナリオ時間制限取得検証
func TestVerificationScenarioTimeLimitSeconds(t *testing.T) {
	tests := []struct {
		name       string
		definition map[string]any
		want       int
	}{
		{
			name: "設定値を取得する",
			definition: map[string]any{
				"timeLimitSeconds": float64(30),
			},
			want: 30,
		},
		{
			name:       "設定値なしはゼロを返す",
			definition: map[string]any{},
			want:       0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scenario := VerificationScenario{Definition: tt.definition}

			if got := VerificationScenarioTimeLimitSeconds(scenario); got != tt.want {
				t.Errorf("VerificationScenarioTimeLimitSeconds() = %d, want %d", got, tt.want)
			}
		})
	}
}
