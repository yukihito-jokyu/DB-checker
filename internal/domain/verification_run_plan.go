package domain

// 検証実行計画
type VerificationRunPlan struct {
	InsertOrder      []VerificationRunPlanTable
	DeleteOrder      []VerificationRunPlanTable
	SQL              []string
	TimeLimitSeconds int
	WarmupRuns       int
	Iterations       int
}

// 検証実行計画テーブル
type VerificationRunPlanTable struct {
	Name     string
	RowCount int
	Columns  []Column
}

// 検証実行計画生成
func NewVerificationRunPlan(scenario VerificationScenario, schema Schema) (VerificationRunPlan, error) {
	draft, err := NewVerificationScenarioDraft(scenario.Name, scenario.PrimaryTable, scenario.Definition)
	if err != nil {
		return VerificationRunPlan{}, err
	}
	preview := PreviewVerificationRun(draft, schema)
	if !preview.Ready {
		return VerificationRunPlan{}, ErrInvalidVerificationScenarioDraft
	}
	plan := VerificationRunPlan{
		InsertOrder:      make([]VerificationRunPlanTable, 0, len(preview.InsertOrder)),
		DeleteOrder:      make([]VerificationRunPlanTable, 0, len(preview.DeleteOrder)),
		SQL:              scenarioSQL(scenario.Definition),
		TimeLimitSeconds: scenarioInteger(scenario.Definition, "timeLimitSeconds"),
		WarmupRuns:       scenarioInteger(scenario.Definition, "warmupRuns"),
		Iterations:       scenarioInteger(scenario.Definition, "iterations"),
	}
	tables := make(map[string]Table, len(schema.Tables))
	for _, table := range schema.Tables {
		tables[table.Name] = table
	}
	for _, table := range preview.InsertOrder {
		plan.InsertOrder = append(plan.InsertOrder, VerificationRunPlanTable{Name: table.Name, RowCount: table.RowCount, Columns: append([]Column{}, tables[table.Name].Columns...)})
	}
	for _, table := range preview.DeleteOrder {
		plan.DeleteOrder = append(plan.DeleteOrder, VerificationRunPlanTable{Name: table.Name, RowCount: table.RowCount, Columns: append([]Column{}, tables[table.Name].Columns...)})
	}

	return plan, nil
}

// シナリオ時間制限取得
func VerificationScenarioTimeLimitSeconds(scenario VerificationScenario) int {
	return scenarioInteger(scenario.Definition, "timeLimitSeconds")
}

// シナリオSQL取得
func scenarioSQL(definition map[string]any) []string {
	values, _ := scenarioStringSlice(definition["sql"])

	return values
}

// シナリオ整数取得
func scenarioInteger(definition map[string]any, key string) int {
	value, _ := definition[key].(float64)

	return int(value)
}
