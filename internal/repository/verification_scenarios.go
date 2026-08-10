package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/yukihito-jokyu/DB-checker/internal/domain"
	apperr "github.com/yukihito-jokyu/DB-checker/internal/errors"
	"modernc.org/sqlite"
	"modernc.org/sqlite/lib"
)

const verificationScenarioDatabaseName = "verification.sqlite3"

const verificationRunFinishBeginMaxAttempts = 5

const verificationRunFinishBeginRetryDelay = 10 * time.Millisecond

var openVerificationScenarioDatabase = sql.Open

var verificationWorkspaceIdentifier = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

var openVerificationWorkspaceDatabase = sql.Open

// 検証実行結果保存SQL操作
type verificationRunResultStore interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// 検証先資格情報取得元
type verificationWorkspaceCredentialSource interface {
	GetCredential(string) (string, bool, error)
}

// 外部検証先リポジトリ
type VerificationWorkspaceRepository struct {
	credentials verificationWorkspaceCredentialSource
	open        func(string, string) (*sql.DB, error)
}

// 外部検証先リポジトリ生成
func NewVerificationWorkspaceRepository(credentials verificationWorkspaceCredentialSource) *VerificationWorkspaceRepository {
	return &VerificationWorkspaceRepository{credentials: credentials, open: openVerificationWorkspaceDatabase}
}

// 外部検証先作成
func (r *VerificationWorkspaceRepository) CreateWorkspace(ctx context.Context, profile domain.Profile, workspaceName string) error {
	if !verificationWorkspaceIdentifier.MatchString(workspaceName) {
		return fmt.Errorf("invalid verification workspace identifier")
	}
	if !domain.IsLocalDatabaseHost(profile.Host) {
		return errors.New("verification workspace host is not allowed")
	}

	password, found, err := r.credentials.GetCredential(profile.ID)
	if err != nil {
		return errors.New("load verification credential")
	}
	if !found {
		return fmt.Errorf("verification credential unavailable")
	}

	driverName, dsn := connectionDSN(profile, password)
	database, err := r.open(driverName, dsn)
	if err != nil {
		return errors.New("open verification connection")
	}
	defer database.Close()

	if err := ctx.Err(); err != nil {
		return errors.New("create verification workspace")
	}
	sourceName := profile.Database
	if profile.DBType == domain.DBTypePostgres {
		sourceName = profile.Schema
	}
	foreignKeys, err := verificationForeignKeys(ctx, database, profile.DBType, sourceName)
	if err != nil {
		return errors.New("inspect verification workspace foreign keys")
	}
	if hasExternalVerificationForeignKey(foreignKeys, sourceName) {
		return errors.New("verification workspace has an external foreign key")
	}
	exists, err := verificationNamespaceExists(ctx, database, profile.DBType, workspaceName)
	if err != nil {
		return errors.New("recover verification workspace")
	}
	// creating状態の再試行では、前回の補償削除に失敗したnamespaceを先に除去する。
	if exists {
		if err := deleteVerificationNamespace(ctx, database, profile.DBType, workspaceName); err != nil {
			return errors.New("recover verification workspace")
		}
	}
	if err := createVerificationNamespace(ctx, database, profile, workspaceName); err != nil {
		return errors.New("create verification workspace")
	}
	if err := copyVerificationStructure(ctx, database, profile, workspaceName, foreignKeys); err != nil {
		if cleanupErr := deleteVerificationNamespace(ctx, database, profile.DBType, workspaceName); cleanupErr != nil {
			return errors.New("cleanup verification workspace")
		}

		return errors.New("copy verification workspace structure")
	}

	return nil
}

// 検証namespace削除
func deleteVerificationNamespace(ctx context.Context, database *sql.DB, dbType domain.DBType, workspaceName string) error {
	statement := "DROP DATABASE IF EXISTS " + quoteVerificationIdentifier(dbType, workspaceName) //nolint:gosec // workspaceNameは内部生成した英数字とアンダースコアだけに検証済み。
	if dbType == domain.DBTypePostgres {
		statement = "DROP SCHEMA IF EXISTS " + quoteVerificationIdentifier(dbType, workspaceName) + " CASCADE"
	}

	_, err := database.ExecContext(ctx, statement)

	return err
}

// 検証namespace作成
func createVerificationNamespace(ctx context.Context, database *sql.DB, profile domain.Profile, workspaceName string) error {
	statement := "CREATE DATABASE " + quoteVerificationIdentifier(profile.DBType, workspaceName) //nolint:gosec // workspaceNameは内部生成した英数字とアンダースコアだけに検証済み。
	if profile.DBType == domain.DBTypePostgres {
		statement = "CREATE SCHEMA " + quoteVerificationIdentifier(profile.DBType, workspaceName)
	}

	_, err := database.ExecContext(ctx, statement)

	return err
}

// 検証namespace存在確認
func verificationNamespaceExists(ctx context.Context, database *sql.DB, dbType domain.DBType, workspaceName string) (bool, error) {
	statement := `SELECT EXISTS(SELECT 1 FROM information_schema.schemata WHERE schema_name = ?)`
	if dbType == domain.DBTypePostgres {
		statement = `SELECT EXISTS(SELECT 1 FROM information_schema.schemata WHERE schema_name = $1)`
	}

	var exists bool
	if err := database.QueryRowContext(ctx, statement, workspaceName).Scan(&exists); err != nil {
		return false, err
	}

	return exists, nil
}

// 検証構造複製
func copyVerificationStructure(ctx context.Context, database *sql.DB, profile domain.Profile, workspaceName string, foreignKeys []verificationForeignKey) error {
	if profile.DBType == domain.DBTypeMySQL {
		return copyMySQLVerificationStructure(ctx, database, profile.Database, workspaceName, foreignKeys)
	}

	return copyPostgresVerificationStructure(ctx, database, profile.Schema, workspaceName, foreignKeys)
}

// MySQL検証構造複製
func copyMySQLVerificationStructure(ctx context.Context, database *sql.DB, sourceName, workspaceName string, foreignKeys []verificationForeignKey) error {
	tables, err := verificationTableNames(ctx, database, domain.DBTypeMySQL, sourceName)
	if err != nil {
		return err
	}
	for _, tableName := range tables {
		statement := "CREATE TABLE " + quoteVerificationIdentifier(domain.DBTypeMySQL, workspaceName) + "." + quoteVerificationIdentifier(domain.DBTypeMySQL, tableName) + " LIKE " + quoteVerificationIdentifier(domain.DBTypeMySQL, sourceName) + "." + quoteVerificationIdentifier(domain.DBTypeMySQL, tableName) //nolint:gosec // テーブル名はinformation_schemaから取得する。
		if _, err := database.ExecContext(ctx, statement); err != nil {
			return err
		}
	}

	return addVerificationForeignKeys(ctx, database, domain.DBTypeMySQL, workspaceName, foreignKeys)
}

// PostgreSQL検証構造複製
func copyPostgresVerificationStructure(ctx context.Context, database *sql.DB, sourceName, workspaceName string, foreignKeys []verificationForeignKey) error {
	tables, err := verificationTableNames(ctx, database, domain.DBTypePostgres, sourceName)
	if err != nil {
		return err
	}
	for _, tableName := range tables {
		statement := "CREATE TABLE " + quoteVerificationIdentifier(domain.DBTypePostgres, workspaceName) + "." + quoteVerificationIdentifier(domain.DBTypePostgres, tableName) + " (LIKE " + quoteVerificationIdentifier(domain.DBTypePostgres, sourceName) + "." + quoteVerificationIdentifier(domain.DBTypePostgres, tableName) + " INCLUDING ALL)" //nolint:gosec // テーブル名はinformation_schemaから取得する。
		if _, err := database.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	sequences, err := postgresVerificationSequences(ctx, database, sourceName)
	if err != nil {
		return err
	}
	for _, sequence := range sequences {
		statement := "CREATE SEQUENCE " + quoteVerificationIdentifier(domain.DBTypePostgres, workspaceName) + "." + quoteVerificationIdentifier(domain.DBTypePostgres, sequence.name) + " AS " + sequence.dataType + " INCREMENT BY " + sequence.increment + " MINVALUE " + sequence.minimum + " MAXVALUE " + sequence.maximum + " START WITH " + sequence.start + " CACHE " + sequence.cache //nolint:gosec // sequence属性はpg_sequencesから取得する。
		if sequence.cycle {
			statement += " CYCLE"
		} else {
			statement += " NO CYCLE"
		}
		if _, err := database.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	if err := copyPostgresSequenceDefaults(ctx, database, sourceName, workspaceName); err != nil {
		return err
	}

	return addVerificationForeignKeys(ctx, database, domain.DBTypePostgres, workspaceName, foreignKeys)
}

// 検証対象テーブル名取得
func verificationTableNames(ctx context.Context, database *sql.DB, dbType domain.DBType, sourceName string) ([]string, error) {
	statement := `SELECT table_name FROM information_schema.tables WHERE table_schema = ? AND table_type = 'BASE TABLE' ORDER BY table_name`
	if dbType == domain.DBTypePostgres {
		statement = `SELECT table_name FROM information_schema.tables WHERE table_schema = $1 AND table_type = 'BASE TABLE' ORDER BY table_name`
	}
	rows, err := database.QueryContext(ctx, statement, sourceName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tables := make([]string, 0)
	for rows.Next() {
		var tableName string
		if err := rows.Scan(&tableName); err != nil {
			return nil, err
		}
		tables = append(tables, tableName)
	}

	return tables, rows.Err()
}

type verificationForeignKey struct {
	name                string
	tableName           string
	columns             []string
	referencedNamespace string
	referencedTable     string
	referencedColumn    []string
	updateRule          string
	deleteRule          string
}

// 検証外部キー取得
func verificationForeignKeys(ctx context.Context, database *sql.DB, dbType domain.DBType, sourceName string) ([]verificationForeignKey, error) {
	placeholder := "?"
	if dbType == domain.DBTypePostgres {
		placeholder = "$1"
	}
	statement := `SELECT kcu.constraint_name, kcu.table_name, kcu.column_name, kcu.ordinal_position, kcu.referenced_table_schema, kcu.referenced_table_name, kcu.referenced_column_name, rc.update_rule, rc.delete_rule FROM information_schema.key_column_usage kcu JOIN information_schema.referential_constraints rc ON rc.constraint_schema = kcu.constraint_schema AND rc.constraint_name = kcu.constraint_name WHERE kcu.table_schema = ` + placeholder + ` AND kcu.referenced_table_name IS NOT NULL ORDER BY kcu.constraint_name, kcu.ordinal_position`
	if dbType == domain.DBTypePostgres {
		statement = `SELECT kcu.constraint_name, kcu.table_name, kcu.column_name, kcu.ordinal_position, ukcu.table_schema, ukcu.table_name, ukcu.column_name, rc.update_rule, rc.delete_rule FROM information_schema.key_column_usage kcu JOIN information_schema.referential_constraints rc ON rc.constraint_schema = kcu.constraint_schema AND rc.constraint_name = kcu.constraint_name JOIN information_schema.key_column_usage ukcu ON ukcu.constraint_catalog = rc.unique_constraint_catalog AND ukcu.constraint_schema = rc.unique_constraint_schema AND ukcu.constraint_name = rc.unique_constraint_name AND ukcu.ordinal_position = kcu.position_in_unique_constraint WHERE kcu.table_schema = ` + placeholder + ` AND kcu.position_in_unique_constraint IS NOT NULL ORDER BY kcu.constraint_name, kcu.ordinal_position`
	}
	rows, err := database.QueryContext(ctx, statement, sourceName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	foreignKeys := make([]verificationForeignKey, 0)
	for rows.Next() {
		var name, tableName, column, referencedNamespace, referencedTable, referencedColumn, updateRule, deleteRule string
		var position int
		if err := rows.Scan(&name, &tableName, &column, &position, &referencedNamespace, &referencedTable, &referencedColumn, &updateRule, &deleteRule); err != nil {
			return nil, err
		}
		if len(foreignKeys) == 0 || foreignKeys[len(foreignKeys)-1].name != name || foreignKeys[len(foreignKeys)-1].tableName != tableName {
			foreignKeys = append(foreignKeys, verificationForeignKey{name: name, tableName: tableName, referencedNamespace: referencedNamespace, referencedTable: referencedTable, updateRule: updateRule, deleteRule: deleteRule})
		}
		last := &foreignKeys[len(foreignKeys)-1]
		last.columns = append(last.columns, column)
		last.referencedColumn = append(last.referencedColumn, referencedColumn)
	}

	return foreignKeys, rows.Err()
}

// 外部namespace参照外部キー判定
func hasExternalVerificationForeignKey(foreignKeys []verificationForeignKey, sourceName string) bool {
	for _, foreignKey := range foreignKeys {
		if foreignKey.referencedNamespace != sourceName {
			return true
		}
	}

	return false
}

// 検証外部キー追加
func addVerificationForeignKeys(ctx context.Context, database *sql.DB, dbType domain.DBType, workspaceName string, foreignKeys []verificationForeignKey) error {
	for _, foreignKey := range foreignKeys {
		statement := "ALTER TABLE " + quoteVerificationIdentifier(dbType, workspaceName) + "." + quoteVerificationIdentifier(dbType, foreignKey.tableName) + " ADD CONSTRAINT " + quoteVerificationIdentifier(dbType, foreignKey.name) + " FOREIGN KEY (" + quoteVerificationIdentifiers(dbType, foreignKey.columns) + ") REFERENCES " + quoteVerificationIdentifier(dbType, workspaceName) + "." + quoteVerificationIdentifier(dbType, foreignKey.referencedTable) + " (" + quoteVerificationIdentifiers(dbType, foreignKey.referencedColumn) + ") ON UPDATE " + foreignKey.updateRule + " ON DELETE " + foreignKey.deleteRule //nolint:gosec // 識別子とルールはDBメタデータ由来。
		if _, err := database.ExecContext(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}

// 識別子列引用
func quoteVerificationIdentifiers(dbType domain.DBType, identifiers []string) string {
	quoted := make([]string, 0, len(identifiers))
	for _, identifier := range identifiers {
		quoted = append(quoted, quoteVerificationIdentifier(dbType, identifier))
	}

	return strings.Join(quoted, ", ")
}

type postgresVerificationSequence struct {
	name      string
	dataType  string
	start     string
	minimum   string
	maximum   string
	increment string
	cycle     bool
	cache     string
}

type postgresVerificationSequenceDefault struct {
	tableName    string
	columnName   string
	sequenceName string
}

// PostgreSQL検証sequence取得
func postgresVerificationSequences(ctx context.Context, database *sql.DB, sourceName string) ([]postgresVerificationSequence, error) {
	rows, err := database.QueryContext(ctx, `SELECT s.sequencename, s.data_type, s.start_value::text, s.min_value::text, s.max_value::text, s.increment_by::text, s.cycle, s.cache_size::text FROM pg_sequences s WHERE s.schemaname = $1 AND NOT EXISTS (SELECT 1 FROM pg_depend d JOIN pg_class t ON t.oid = d.refobjid JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = d.refobjsubid WHERE d.objid = to_regclass(format('%I.%I', s.schemaname, s.sequencename)) AND a.attidentity <> '') ORDER BY s.sequencename`, sourceName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	sequences := make([]postgresVerificationSequence, 0)
	for rows.Next() {
		var sequence postgresVerificationSequence
		if err := rows.Scan(&sequence.name, &sequence.dataType, &sequence.start, &sequence.minimum, &sequence.maximum, &sequence.increment, &sequence.cycle, &sequence.cache); err != nil {
			return nil, err
		}
		sequences = append(sequences, sequence)
	}

	return sequences, rows.Err()
}

// PostgreSQL sequence既定値複製
func copyPostgresSequenceDefaults(ctx context.Context, database *sql.DB, sourceName, workspaceName string) error {
	defaults, err := postgresVerificationSequenceDefaults(ctx, database, sourceName)
	if err != nil {
		return err
	}

	for _, sequenceDefault := range defaults {
		sequenceReference := quoteVerificationIdentifier(domain.DBTypePostgres, workspaceName) + "." + quoteVerificationIdentifier(domain.DBTypePostgres, sequenceDefault.sequenceName)
		statement := "ALTER TABLE " + quoteVerificationIdentifier(domain.DBTypePostgres, workspaceName) + "." + quoteVerificationIdentifier(domain.DBTypePostgres, sequenceDefault.tableName) + " ALTER COLUMN " + quoteVerificationIdentifier(domain.DBTypePostgres, sequenceDefault.columnName) + " SET DEFAULT nextval('" + quoteVerificationString(sequenceReference) + "'::regclass)" //nolint:gosec // テーブル・列・sequence名はDBカタログ由来。
		if _, err := database.ExecContext(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}

// PostgreSQL sequence既定値取得
func postgresVerificationSequenceDefaults(ctx context.Context, database *sql.DB, sourceName string) ([]postgresVerificationSequenceDefault, error) {
	rows, err := database.QueryContext(ctx, `SELECT table_class.relname, attribute.attname, sequence_class.relname FROM pg_attrdef attribute_default JOIN pg_class table_class ON table_class.oid = attribute_default.adrelid JOIN pg_namespace table_namespace ON table_namespace.oid = table_class.relnamespace JOIN pg_attribute attribute ON attribute.attrelid = table_class.oid AND attribute.attnum = attribute_default.adnum JOIN pg_depend default_dependency ON default_dependency.classid = 'pg_attrdef'::regclass AND default_dependency.objid = attribute_default.oid AND default_dependency.refclassid = 'pg_class'::regclass JOIN pg_class sequence_class ON sequence_class.oid = default_dependency.refobjid AND sequence_class.relkind = 'S' JOIN pg_namespace sequence_namespace ON sequence_namespace.oid = sequence_class.relnamespace WHERE table_namespace.nspname = $1 AND sequence_namespace.nspname = $1 ORDER BY table_class.relname, attribute.attnum`, sourceName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	defaults := make([]postgresVerificationSequenceDefault, 0)
	for rows.Next() {
		var sequenceDefault postgresVerificationSequenceDefault
		if err := rows.Scan(&sequenceDefault.tableName, &sequenceDefault.columnName, &sequenceDefault.sequenceName); err != nil {
			return nil, err
		}
		defaults = append(defaults, sequenceDefault)
	}

	return defaults, rows.Err()
}

// 外部検証先削除
func (r *VerificationWorkspaceRepository) DeleteWorkspace(ctx context.Context, profile domain.Profile, workspaceName string) error {
	if !verificationWorkspaceIdentifier.MatchString(workspaceName) {
		return fmt.Errorf("invalid verification workspace identifier")
	}
	if !domain.IsLocalDatabaseHost(profile.Host) {
		return errors.New("verification workspace host is not allowed")
	}

	password, found, err := r.credentials.GetCredential(profile.ID)
	if err != nil {
		return errors.New("load verification credential")
	}
	if !found {
		return fmt.Errorf("verification credential unavailable")
	}

	driverName, dsn := connectionDSN(profile, password)
	database, err := r.open(driverName, dsn)
	if err != nil {
		return errors.New("open verification connection")
	}
	defer database.Close()

	if err := deleteVerificationNamespace(ctx, database, profile.DBType, workspaceName); err != nil {
		return errors.New("delete verification workspace")
	}

	return nil
}

// 検証先識別子引用
func quoteVerificationIdentifier(dbType domain.DBType, identifier string) string {
	if dbType == domain.DBTypeMySQL {
		return "`" + strings.ReplaceAll(identifier, "`", "``") + "`"
	}

	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}

// SQL文字列引用
func quoteVerificationString(value string) string {
	return strings.ReplaceAll(value, "'", "''")
}

// SQLite検証シナリオリポジトリ
type SQLiteVerificationScenarioRepository struct {
	databasePath string
}

// SQLite検証シナリオリポジトリ生成
func NewSQLiteVerificationScenarioRepository(configDir string) *SQLiteVerificationScenarioRepository {
	return &SQLiteVerificationScenarioRepository{databasePath: filepath.Join(configDir, verificationScenarioDatabaseName)}
}

// シナリオDB初期化
func (r *SQLiteVerificationScenarioRepository) Initialize(ctx context.Context) error {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	if err := migrateVerificationScenarioDatabase(ctx, database); err != nil {
		return err
	}

	return nil
}

// 検証シナリオ保存
func (r *SQLiteVerificationScenarioRepository) CreateVerificationScenario(ctx context.Context, profileID string, scenario domain.VerificationScenario) error {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	definitionJSON, err := json.Marshal(scenario.Definition)
	if err != nil {
		return fmt.Errorf("encode verification scenario definition: %w", err)
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO scenarios (id, profile_id, name, primary_table, definition_json, workspace_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, scenario.ID, profileID, scenario.Name, scenario.PrimaryTable, string(definitionJSON), nil, scenario.CreatedAt.UTC().Format(time.RFC3339Nano), scenario.UpdatedAt.UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("insert verification scenario: %w", err)
	}

	return nil
}

// 検証シナリオ一覧取得
func (r *SQLiteVerificationScenarioRepository) ListVerificationScenarios(ctx context.Context, profileID string) ([]domain.VerificationScenarioSummary, error) {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return nil, fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	rows, err := database.QueryContext(ctx, `SELECT id, name, primary_table, updated_at FROM scenarios WHERE profile_id = ? ORDER BY updated_at DESC, id ASC`, profileID)
	if err != nil {
		return nil, fmt.Errorf("query verification scenarios: %w", err)
	}
	defer rows.Close()

	scenarios := make([]domain.VerificationScenarioSummary, 0)
	for rows.Next() {
		var scenario domain.VerificationScenarioSummary
		var updatedAt string
		if err := rows.Scan(&scenario.ID, &scenario.Name, &scenario.PrimaryTable, &updatedAt); err != nil {
			return nil, fmt.Errorf("scan verification scenario: %w", err)
		}

		scenario.UpdatedAt, err = time.Parse(time.RFC3339, updatedAt)
		if err != nil {
			return nil, fmt.Errorf("parse verification scenario updated time: %w", err)
		}
		scenarios = append(scenarios, scenario)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate verification scenarios: %w", err)
	}

	return scenarios, nil
}

// 検証実行履歴一覧取得
func (r *SQLiteVerificationScenarioRepository) ListVerificationRuns(ctx context.Context, profileID, scenarioID string) ([]domain.VerificationRunSummary, error) {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return nil, fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	rows, err := database.QueryContext(ctx, `SELECT id, state FROM verification_runs WHERE profile_id = ? AND scenario_id = ? ORDER BY rowid DESC`, profileID, scenarioID)
	if err != nil {
		return nil, fmt.Errorf("query verification runs: %w", err)
	}
	defer rows.Close()

	runs := make([]domain.VerificationRunSummary, 0)
	for rows.Next() {
		var run domain.VerificationRunSummary
		if err := rows.Scan(&run.RunID, &run.State); err != nil {
			return nil, fmt.Errorf("scan verification run: %w", err)
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate verification runs: %w", err)
	}

	return runs, nil
}

// 検証シナリオ詳細取得
func (r *SQLiteVerificationScenarioRepository) GetVerificationScenario(ctx context.Context, profileID, scenarioID string) (domain.VerificationScenario, bool, error) {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return domain.VerificationScenario{}, false, fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	var id, name, primaryTable, definitionJSON, createdAtValue, updatedAtValue string
	var workspaceName sql.NullString
	err = database.QueryRowContext(ctx, `SELECT id, name, primary_table, definition_json, workspace_name, created_at, updated_at FROM scenarios WHERE profile_id = ? AND id = ?`, profileID, scenarioID).Scan(&id, &name, &primaryTable, &definitionJSON, &workspaceName, &createdAtValue, &updatedAtValue)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.VerificationScenario{}, false, nil
	}
	if err != nil {
		return domain.VerificationScenario{}, false, fmt.Errorf("query verification scenario: %w", err)
	}

	createdAt, err := time.Parse(time.RFC3339, createdAtValue)
	if err != nil {
		return domain.VerificationScenario{}, false, fmt.Errorf("parse verification scenario created time: %w", err)
	}
	updatedAt, err := time.Parse(time.RFC3339, updatedAtValue)
	if err != nil {
		return domain.VerificationScenario{}, false, fmt.Errorf("parse verification scenario updated time: %w", err)
	}

	var workspaceNameValue *string
	if workspaceName.Valid {
		workspaceNameValue = &workspaceName.String
	}
	scenario, err := domain.NewVerificationScenario(id, name, primaryTable, []byte(definitionJSON), workspaceNameValue, createdAt, updatedAt)
	if err != nil {
		return domain.VerificationScenario{}, false, fmt.Errorf("decode verification scenario: %w", err)
	}

	return scenario, true, nil
}

// 検証シナリオ更新
func (r *SQLiteVerificationScenarioRepository) UpdateVerificationScenario(ctx context.Context, profileID string, scenario domain.VerificationScenario) (bool, error) {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return false, fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	definitionJSON, err := json.Marshal(scenario.Definition)
	if err != nil {
		return false, fmt.Errorf("encode verification scenario definition: %w", err)
	}

	result, err := database.ExecContext(ctx, `UPDATE scenarios SET name = ?, primary_table = ?, definition_json = ?, updated_at = ? WHERE profile_id = ? AND id = ?`, scenario.Name, scenario.PrimaryTable, string(definitionJSON), scenario.UpdatedAt.UTC().Format(time.RFC3339Nano), profileID, scenario.ID)
	if err != nil {
		return false, fmt.Errorf("update verification scenario: %w", err)
	}

	updated, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("count updated verification scenarios: %w", err)
	}

	return updated > 0, nil
}

// 検証シナリオ削除
func (r *SQLiteVerificationScenarioRepository) DeleteVerificationScenario(ctx context.Context, profileID, scenarioID string, removeWorkspace bool) (bool, bool, bool, error) {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return false, false, false, fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	transaction, err := database.BeginTx(ctx, nil)
	if err != nil {
		return false, false, false, fmt.Errorf("begin verification scenario deletion: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()

	var workspaceActive, runActive bool
	if err := transaction.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM verification_workspaces WHERE profile_id = ? AND scenario_id = ? AND state IN ('creating', 'active', 'test'))`, profileID, scenarioID).Scan(&workspaceActive); err != nil {
		return false, false, false, fmt.Errorf("check verification workspace state: %w", err)
	}
	if err := transaction.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM verification_runs WHERE profile_id = ? AND scenario_id = ? AND state IN ('prepared', 'running', 'canceling'))`, profileID, scenarioID).Scan(&runActive); err != nil {
		return false, false, false, fmt.Errorf("check verification run state: %w", err)
	}
	if workspaceActive || runActive {
		return false, false, true, nil
	}
	if removeWorkspace {
		return false, false, false, errors.New("verification workspace removal must be coordinated by usecase")
	}

	result, err := transaction.ExecContext(ctx, `DELETE FROM scenarios WHERE profile_id = ? AND id = ?`, profileID, scenarioID)
	if err != nil {
		return false, false, false, fmt.Errorf("delete verification scenario: %w", err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return false, false, false, fmt.Errorf("count deleted verification scenarios: %w", err)
	}
	if deleted == 0 {
		return false, false, false, nil
	}

	if err := transaction.Commit(); err != nil {
		return false, false, false, fmt.Errorf("commit verification scenario deletion: %w", err)
	}

	return true, false, false, nil
}

// 検証ワークスペース取得
func (r *SQLiteVerificationScenarioRepository) GetVerificationWorkspace(ctx context.Context, profileID, scenarioID string) (string, string, bool, error) {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return "", "", false, fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()
	var name, state string
	err = database.QueryRowContext(ctx, `SELECT workspace_name, state FROM verification_workspaces WHERE profile_id = ? AND scenario_id = ?`, profileID, scenarioID).Scan(&name, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("query verification workspace: %w", err)
	}

	return state, name, true, nil
}

// 検証ワークスペース保存
func (r *SQLiteVerificationScenarioRepository) SaveVerificationWorkspace(ctx context.Context, profileID, scenarioID, name, state string) error {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()
	_, err = database.ExecContext(ctx, `INSERT INTO verification_workspaces (profile_id, scenario_id, workspace_name, state) VALUES (?, ?, ?, ?) ON CONFLICT(profile_id, scenario_id) DO UPDATE SET workspace_name = excluded.workspace_name, state = excluded.state`, profileID, scenarioID, name, state)
	if err != nil {
		return fmt.Errorf("save verification workspace: %w", err)
	}

	return nil
}

// 検証ワークスペース削除
func (r *SQLiteVerificationScenarioRepository) DeleteVerificationWorkspace(ctx context.Context, profileID, scenarioID string) error {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()
	if _, err := database.ExecContext(ctx, `DELETE FROM verification_workspaces WHERE profile_id = ? AND scenario_id = ?`, profileID, scenarioID); err != nil {
		return fmt.Errorf("delete verification workspace: %w", err)
	}

	return nil
}

// 現在の検証ワークスペース取得
func (r *SQLiteVerificationScenarioRepository) GetCurrentVerificationWorkspace(ctx context.Context, profileID string) (string, bool, error) {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return "", false, fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	var scenarioID string
	err = database.QueryRowContext(ctx, `SELECT scenario_id FROM current_verification_workspaces WHERE profile_id = ?`, profileID).Scan(&scenarioID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("query current verification workspace: %w", err)
	}

	return scenarioID, true, nil
}

// 現在の検証ワークスペース保存
func (r *SQLiteVerificationScenarioRepository) SaveCurrentVerificationWorkspace(ctx context.Context, profileID, scenarioID string) error {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	if _, err := database.ExecContext(ctx, `INSERT INTO current_verification_workspaces (profile_id, scenario_id) VALUES (?, ?) ON CONFLICT(profile_id) DO UPDATE SET scenario_id = excluded.scenario_id`, profileID, scenarioID); err != nil {
		return fmt.Errorf("save current verification workspace: %w", err)
	}

	return nil
}

// 現在の検証ワークスペース削除
func (r *SQLiteVerificationScenarioRepository) DeleteCurrentVerificationWorkspace(ctx context.Context, profileID, scenarioID string) error {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	if _, err := database.ExecContext(ctx, `DELETE FROM current_verification_workspaces WHERE profile_id = ? AND scenario_id = ?`, profileID, scenarioID); err != nil {
		return fmt.Errorf("delete current verification workspace: %w", err)
	}

	return nil
}

// 検証実行状態作成
func (r *SQLiteVerificationScenarioRepository) CreateVerificationRun(ctx context.Context, profileID, scenarioID, runID string) error {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()
	if _, err := database.ExecContext(ctx, `INSERT INTO verification_runs (id, profile_id, scenario_id, state) VALUES (?, ?, ?, 'prepared')`, runID, profileID, scenarioID); err != nil {
		if isActiveVerificationRunConstraintError(err) {
			return fmt.Errorf("insert verification run: %w", apperr.ErrVerificationRunAlreadyActive)
		}

		return fmt.Errorf("insert verification run: %w", err)
	}

	return nil
}

// 実行中run一意制約違反判定
func isActiveVerificationRunConstraintError(err error) bool {
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) || sqliteErr.Code() != sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return false
	}

	return strings.Contains(sqliteErr.Error(), "verification_runs.profile_id, verification_runs.scenario_id")
}

// 検証実行状態取得
func (r *SQLiteVerificationScenarioRepository) GetVerificationRunState(ctx context.Context, profileID, runID string) (string, string, bool, error) {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return "", "", false, fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	var scenarioID, state string
	err = database.QueryRowContext(ctx, `SELECT scenario_id, state FROM verification_runs WHERE profile_id = ? AND id = ?`, profileID, runID).Scan(&scenarioID, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("query verification run: %w", err)
	}

	return scenarioID, state, true, nil
}

// 検証実行詳細取得
func (r *SQLiteVerificationScenarioRepository) GetVerificationRun(ctx context.Context, profileID, runID string) (domain.VerificationRun, bool, error) {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return domain.VerificationRun{}, false, fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	run := domain.VerificationRun{PhaseCounts: []domain.VerificationRunPhaseCount{}, Measurements: []domain.VerificationRunMeasurement{}, Observations: []domain.VerificationRunObservation{}, PlanSummaries: []domain.VerificationRunPlanSummary{}}
	err = database.QueryRowContext(ctx, `SELECT id, scenario_id, state FROM verification_runs WHERE profile_id = ? AND id = ?`, profileID, runID).Scan(&run.RunID, &run.ScenarioID, &run.State)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.VerificationRun{}, false, nil
	}
	if err != nil {
		return domain.VerificationRun{}, false, fmt.Errorf("query verification run detail: %w", err)
	}
	if err := loadVerificationRunDetails(ctx, database, &run); err != nil {
		return domain.VerificationRun{}, false, err
	}

	return run, true, nil
}

// 検証実行結果保存
func (r *SQLiteVerificationScenarioRepository) SaveVerificationRunResult(ctx context.Context, profileID string, run domain.VerificationRun) (bool, error) {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return false, fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	transaction, err := database.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin verification run result save: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()

	saved, err := saveVerificationRunResult(ctx, transaction, profileID, run)
	if err != nil {
		return false, err
	}
	if !saved {
		return false, nil
	}
	if err := transaction.Commit(); err != nil {
		return false, fmt.Errorf("commit verification run result save: %w", err)
	}

	return true, nil
}

// 検証実行終端化と結果保存
func (r *SQLiteVerificationScenarioRepository) FinishVerificationRun(ctx context.Context, profileID string, run domain.VerificationRun) (string, bool, error) {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return "", false, fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	connection, err := database.Conn(ctx)
	if err != nil {
		return "", false, fmt.Errorf("acquire verification run finish connection: %w", err)
	}
	defer connection.Close()

	if err := beginImmediateVerificationRunFinish(ctx, connection); err != nil {
		return "", false, err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = connection.ExecContext(context.Background(), "ROLLBACK")
		}
	}()

	var currentState string
	err = connection.QueryRowContext(ctx, `SELECT state FROM verification_runs WHERE profile_id = ? AND scenario_id = ? AND id = ?`, profileID, run.ScenarioID, run.RunID).Scan(&currentState)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("query verification run state: %w", err)
	}
	if currentState != "prepared" && currentState != "running" && currentState != "canceling" {
		return "", false, nil
	}
	if currentState == "canceling" {
		run.State = "canceled"
	}
	result, err := connection.ExecContext(ctx, `UPDATE verification_runs SET state = ? WHERE profile_id = ? AND scenario_id = ? AND id = ? AND state = ?`, run.State, profileID, run.ScenarioID, run.RunID, currentState)
	if err != nil {
		return "", false, fmt.Errorf("finish verification run state: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return "", false, fmt.Errorf("count finished verification runs: %w", err)
	}
	if updated != 1 {
		return "", false, nil
	}
	if _, err := saveVerificationRunResult(ctx, connection, profileID, run); err != nil {
		return "", false, err
	}
	if _, err := connection.ExecContext(ctx, "COMMIT"); err != nil {
		return "", false, fmt.Errorf("commit verification run finish: %w", err)
	}
	committed = true

	return run.State, true, nil
}

// 検証実行終端化即時トランザクション開始
func beginImmediateVerificationRunFinish(ctx context.Context, connection *sql.Conn) error {
	for attempt := 0; ; attempt++ {
		if attempt == verificationRunFinishBeginMaxAttempts {
			return fmt.Errorf("begin immediate verification run finish: SQLite busy after %d attempts", verificationRunFinishBeginMaxAttempts)
		}
		if _, err := connection.ExecContext(ctx, "BEGIN IMMEDIATE"); err == nil {
			return nil
		} else if !isSQLiteBusyError(err) {
			return fmt.Errorf("begin immediate verification run finish: %w", err)
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("begin immediate verification run finish: %w", ctx.Err())
		case <-time.After(verificationRunFinishBeginRetryDelay):
		}
	}
}

// SQLite書込み競合判定
func isSQLiteBusyError(err error) bool {
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) {
		return false
	}

	return sqliteErr.Code() == sqlite3.SQLITE_BUSY || sqliteErr.Code() == sqlite3.SQLITE_LOCKED
}

// 検証実行結果保存処理
func saveVerificationRunResult(ctx context.Context, store verificationRunResultStore, profileID string, run domain.VerificationRun) (bool, error) {
	var found bool
	if err := store.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM verification_runs WHERE profile_id = ? AND scenario_id = ? AND id = ?)`, profileID, run.ScenarioID, run.RunID).Scan(&found); err != nil {
		return false, fmt.Errorf("check verification run result ownership: %w", err)
	}
	if !found {
		return false, nil
	}
	for _, statement := range []string{
		`DELETE FROM verification_run_phase_counts WHERE run_id = ?`,
		`DELETE FROM verification_run_measurements WHERE run_id = ?`,
		`DELETE FROM verification_run_observations WHERE run_id = ?`,
		`DELETE FROM verification_run_plan_summaries WHERE run_id = ?`,
	} {
		if _, err := store.ExecContext(ctx, statement, run.RunID); err != nil {
			return false, fmt.Errorf("clear verification run result: %w", err)
		}
	}
	for _, value := range run.PhaseCounts {
		if _, err := store.ExecContext(ctx, `INSERT INTO verification_run_phase_counts (run_id, phase, completed, total, succeeded, failed) VALUES (?, ?, ?, ?, ?, ?)`, run.RunID, value.Phase, value.Completed, value.Total, value.Succeeded, value.Failed); err != nil {
			return false, fmt.Errorf("save verification run phase count: %w", err)
		}
	}
	for _, value := range run.Measurements {
		if _, err := store.ExecContext(ctx, `INSERT INTO verification_run_measurements (run_id, name, elapsed_milliseconds, row_count, failed) VALUES (?, ?, ?, ?, ?)`, run.RunID, value.Name, value.ElapsedMilliseconds, value.RowCount, value.Failed); err != nil {
			return false, fmt.Errorf("save verification run measurement: %w", err)
		}
	}
	for _, value := range run.Observations {
		if _, err := store.ExecContext(ctx, `INSERT INTO verification_run_observations (run_id, kind, message) VALUES (?, ?, ?)`, run.RunID, value.Kind, value.Message); err != nil {
			return false, fmt.Errorf("save verification run observation: %w", err)
		}
	}
	for _, value := range run.PlanSummaries {
		if _, err := store.ExecContext(ctx, `INSERT INTO verification_run_plan_summaries (run_id, operation, node_type, estimated_rows, actual_rows, uses_index) VALUES (?, ?, ?, ?, ?, ?)`, run.RunID, value.Operation, value.NodeType, value.EstimatedRows, value.ActualRows, value.UsesIndex); err != nil {
			return false, fmt.Errorf("save verification run plan summary: %w", err)
		}
	}

	return true, nil
}

// 検証実行詳細読込
func loadVerificationRunDetails(ctx context.Context, database *sql.DB, run *domain.VerificationRun) error {
	phaseRows, err := database.QueryContext(ctx, `SELECT phase, completed, total, succeeded, failed FROM verification_run_phase_counts WHERE run_id = ? ORDER BY rowid`, run.RunID)
	if err != nil {
		return fmt.Errorf("query verification run phase counts: %w", err)
	}
	defer phaseRows.Close()
	for phaseRows.Next() {
		var value domain.VerificationRunPhaseCount
		if err := phaseRows.Scan(&value.Phase, &value.Completed, &value.Total, &value.Succeeded, &value.Failed); err != nil {
			return fmt.Errorf("scan verification run phase count: %w", err)
		}
		run.PhaseCounts = append(run.PhaseCounts, value)
	}
	if err := phaseRows.Err(); err != nil {
		return fmt.Errorf("iterate verification run phase counts: %w", err)
	}
	measurementRows, err := database.QueryContext(ctx, `SELECT name, elapsed_milliseconds, row_count, failed FROM verification_run_measurements WHERE run_id = ? ORDER BY rowid`, run.RunID)
	if err != nil {
		return fmt.Errorf("query verification run measurements: %w", err)
	}
	defer measurementRows.Close()
	for measurementRows.Next() {
		var value domain.VerificationRunMeasurement
		if err := measurementRows.Scan(&value.Name, &value.ElapsedMilliseconds, &value.RowCount, &value.Failed); err != nil {
			return fmt.Errorf("scan verification run measurement: %w", err)
		}
		run.Measurements = append(run.Measurements, value)
	}
	if err := measurementRows.Err(); err != nil {
		return fmt.Errorf("iterate verification run measurements: %w", err)
	}
	observationRows, err := database.QueryContext(ctx, `SELECT kind, message FROM verification_run_observations WHERE run_id = ? ORDER BY rowid`, run.RunID)
	if err != nil {
		return fmt.Errorf("query verification run observations: %w", err)
	}
	defer observationRows.Close()
	for observationRows.Next() {
		var value domain.VerificationRunObservation
		if err := observationRows.Scan(&value.Kind, &value.Message); err != nil {
			return fmt.Errorf("scan verification run observation: %w", err)
		}
		run.Observations = append(run.Observations, value)
	}
	if err := observationRows.Err(); err != nil {
		return fmt.Errorf("iterate verification run observations: %w", err)
	}
	planRows, err := database.QueryContext(ctx, `SELECT operation, node_type, estimated_rows, actual_rows, uses_index FROM verification_run_plan_summaries WHERE run_id = ? ORDER BY rowid`, run.RunID)
	if err != nil {
		return fmt.Errorf("query verification run plan summaries: %w", err)
	}
	defer planRows.Close()
	for planRows.Next() {
		var value domain.VerificationRunPlanSummary
		var estimatedRows, actualRows sql.NullInt64
		if err := planRows.Scan(&value.Operation, &value.NodeType, &estimatedRows, &actualRows, &value.UsesIndex); err != nil {
			return fmt.Errorf("scan verification run plan summary: %w", err)
		}
		if estimatedRows.Valid {
			rowCount := int(estimatedRows.Int64)
			value.EstimatedRows = &rowCount
		}
		if actualRows.Valid {
			rowCount := int(actualRows.Int64)
			value.ActualRows = &rowCount
		}
		run.PlanSummaries = append(run.PlanSummaries, value)
	}
	if err := planRows.Err(); err != nil {
		return fmt.Errorf("iterate verification run plan summaries: %w", err)
	}

	return nil
}

// 実行中の検証実行状態取得
func (r *SQLiteVerificationScenarioRepository) GetActiveVerificationRun(ctx context.Context, profileID, scenarioID string) (string, string, bool, error) {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return "", "", false, fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	var runID, state string
	err = database.QueryRowContext(ctx, `SELECT id, state FROM verification_runs WHERE profile_id = ? AND scenario_id = ? AND state IN ('prepared', 'running', 'canceling') ORDER BY rowid DESC LIMIT 1`, profileID, scenarioID).Scan(&runID, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("query active verification run: %w", err)
	}

	return runID, state, true, nil
}

// 検証実行状態更新
func (r *SQLiteVerificationScenarioRepository) UpdateVerificationRunState(ctx context.Context, profileID, runID, state string) (bool, error) {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return false, fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()
	result, err := database.ExecContext(ctx, `UPDATE verification_runs SET state = ? WHERE profile_id = ? AND id = ?`, state, profileID, runID)
	if err != nil {
		return false, fmt.Errorf("update verification run: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("count updated verification runs: %w", err)
	}

	return updated > 0, nil
}

// 検証実行中断状態の条件付き更新
func (r *SQLiteVerificationScenarioRepository) CancelVerificationRun(ctx context.Context, profileID, runID string) (bool, error) {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return false, fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	result, err := database.ExecContext(ctx, `UPDATE verification_runs SET state = 'canceling' WHERE profile_id = ? AND id = ? AND state IN ('prepared', 'running')`, profileID, runID)
	if err != nil {
		return false, fmt.Errorf("cancel verification run: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("count canceled verification runs: %w", err)
	}

	return updated > 0, nil
}

// 検証シナリオ使用中判定
func (r *SQLiteVerificationScenarioRepository) IsVerificationScenarioBusy(ctx context.Context, profileID, scenarioID string) (bool, error) {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return false, fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()
	var busy bool
	err = database.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM verification_workspaces WHERE profile_id = ? AND scenario_id = ? AND state IN ('creating', 'active', 'test', 'deleting')) OR EXISTS(SELECT 1 FROM verification_runs WHERE profile_id = ? AND scenario_id = ? AND state IN ('prepared', 'running', 'canceling'))`, profileID, scenarioID, profileID, scenarioID).Scan(&busy)
	if err != nil {
		return false, fmt.Errorf("check verification scenario busy state: %w", err)
	}

	return busy, nil
}

// 検証実行使用中判定
func (r *SQLiteVerificationScenarioRepository) IsVerificationRunBusy(ctx context.Context, profileID, scenarioID string) (bool, error) {
	database, err := openVerificationScenarioDatabase("sqlite", r.databasePath)
	if err != nil {
		return false, fmt.Errorf("open verification scenario database: %w", err)
	}
	defer database.Close()

	var busy bool
	err = database.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM verification_runs WHERE profile_id = ? AND scenario_id = ? AND state IN ('prepared', 'running', 'canceling'))`, profileID, scenarioID).Scan(&busy)
	if err != nil {
		return false, fmt.Errorf("check verification run state: %w", err)
	}

	return busy, nil
}

// シナリオDBマイグレーション
func migrateVerificationScenarioDatabase(ctx context.Context, database *sql.DB) error {
	var version int
	if err := database.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read verification scenario schema version: %w", err)
	}
	if version > 6 {
		return fmt.Errorf("unsupported verification scenario schema version")
	}
	transaction, err := database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin verification scenario migration: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()

	if version == 0 {
		if _, err := transaction.ExecContext(ctx, `CREATE TABLE scenarios (
		id TEXT PRIMARY KEY,
		profile_id TEXT NOT NULL,
		name TEXT NOT NULL,
		primary_table TEXT NOT NULL,
		definition_json TEXT NOT NULL,
		workspace_name TEXT,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
		)`); err != nil {
			return fmt.Errorf("create verification scenarios table: %w", err)
		}
		if _, err := transaction.ExecContext(ctx, `CREATE INDEX idx_scenarios_profile_updated_at ON scenarios (profile_id, updated_at DESC, id ASC)`); err != nil {
			return fmt.Errorf("create verification scenario index: %w", err)
		}
	}
	if version < 2 {
		if _, err := transaction.ExecContext(ctx, `CREATE TABLE verification_workspaces (
		profile_id TEXT NOT NULL,
		scenario_id TEXT NOT NULL,
		workspace_name TEXT NOT NULL DEFAULT '',
		state TEXT NOT NULL,
		PRIMARY KEY (profile_id, scenario_id)
	)`); err != nil {
			return fmt.Errorf("create verification workspaces table: %w", err)
		}
	}
	if version < 2 {
		if _, err := transaction.ExecContext(ctx, `CREATE TABLE verification_runs (
		id TEXT PRIMARY KEY,
		profile_id TEXT NOT NULL,
		scenario_id TEXT NOT NULL,
		state TEXT NOT NULL
	)`); err != nil {
			return fmt.Errorf("create verification runs table: %w", err)
		}
	}
	if version == 2 {
		if _, err := transaction.ExecContext(ctx, `ALTER TABLE verification_workspaces ADD COLUMN workspace_name TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("add verification workspace name: %w", err)
		}
	}
	if version < 4 {
		if _, err := transaction.ExecContext(ctx, `CREATE TABLE current_verification_workspaces (
		profile_id TEXT PRIMARY KEY,
		scenario_id TEXT NOT NULL
	)`); err != nil {
			return fmt.Errorf("create current verification workspaces table: %w", err)
		}
	}
	if _, err := transaction.ExecContext(ctx, `UPDATE verification_workspaces SET state = 'inactive' WHERE state = 'test'`); err != nil {
		return fmt.Errorf("normalize verification workspace state: %w", err)
	}
	if _, err := transaction.ExecContext(ctx, `UPDATE verification_runs SET state = 'canceled' WHERE state IN ('prepared', 'running', 'canceling')`); err != nil {
		return fmt.Errorf("cancel interrupted verification runs: %w", err)
	}
	if _, err := transaction.ExecContext(ctx, `DELETE FROM current_verification_workspaces`); err != nil {
		return fmt.Errorf("reset current verification workspaces: %w", err)
	}
	if version < 5 {
		if _, err := transaction.ExecContext(ctx, `CREATE UNIQUE INDEX idx_verification_runs_active_per_scenario ON verification_runs (profile_id, scenario_id) WHERE state IN ('prepared', 'running', 'canceling')`); err != nil {
			return fmt.Errorf("create active verification run index: %w", err)
		}
	}
	if version < 6 {
		for _, statement := range []string{
			`CREATE TABLE verification_run_phase_counts (run_id TEXT NOT NULL, phase TEXT NOT NULL, completed INTEGER NOT NULL, total INTEGER NOT NULL, succeeded INTEGER NOT NULL, failed INTEGER NOT NULL)`,
			`CREATE TABLE verification_run_measurements (run_id TEXT NOT NULL, name TEXT NOT NULL, elapsed_milliseconds INTEGER NOT NULL, row_count INTEGER NOT NULL, failed INTEGER NOT NULL)`,
			`CREATE TABLE verification_run_observations (run_id TEXT NOT NULL, kind TEXT NOT NULL, message TEXT NOT NULL)`,
			`CREATE TABLE verification_run_plan_summaries (run_id TEXT NOT NULL, operation TEXT NOT NULL, node_type TEXT NOT NULL, estimated_rows INTEGER, actual_rows INTEGER, uses_index INTEGER NOT NULL)`,
		} {
			if _, err := transaction.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("create verification run result table: %w", err)
			}
		}
	}
	if _, err := transaction.ExecContext(ctx, "PRAGMA user_version = 6"); err != nil {
		return fmt.Errorf("write verification scenario schema version: %w", err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("commit verification scenario migration: %w", err)
	}

	return nil
}
