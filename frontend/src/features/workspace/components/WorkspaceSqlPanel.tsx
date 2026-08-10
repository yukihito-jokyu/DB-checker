import type { wails } from "@wails/go/models";

import { Button } from "@/components/ui/button";

export function WorkspaceSqlPanel({
  onExecute,
  onExplain,
  onSQLChange,
  plan,
  sql,
  sqlResult,
}: {
  onExecute?: () => void;
  onExplain?: () => void;
  onSQLChange?: (value: string) => void;
  plan?: wails.ExecutionPlanResponse;
  sql?: string;
  sqlResult?: wails.SQLExecutionResponse;
}) {
  if (plan) {
    return (
      <section className="mt-3" aria-label="実行計画">
        <p className="text-xs text-muted-foreground">
          DBMS固有の実行計画を表示します。
        </p>
        <pre className="mt-3 overflow-auto rounded-lg border bg-muted/20 p-3 text-xs leading-5">
          {plan.rawPlan || JSON.stringify(plan.nodes, null, 2)}
        </pre>
      </section>
    );
  }
  return (
    <section className="mt-3">
      <p className="text-xs text-muted-foreground">
        任意のSQLを実行・計測します。DDLは対象外です。
      </p>
      <textarea
        aria-label="通常 SQL"
        className="mt-5 min-h-32 w-full rounded border bg-slate-950 p-3 font-mono text-sm text-white"
        value={sql ?? ""}
        onChange={(event) => onSQLChange?.(event.target.value)}
      />
      <div className="mt-2 flex gap-2">
        <Button onClick={onExecute}>実行</Button>
        <Button onClick={onExplain} variant="outline">
          EXPLAIN
        </Button>
      </div>
      {sqlResult ? (
        <section aria-label="SQL 実行結果">
          <pre className="mt-4 overflow-auto rounded border p-3 text-xs">
            {JSON.stringify(sqlResult, null, 2)}
          </pre>
        </section>
      ) : null}
    </section>
  );
}
