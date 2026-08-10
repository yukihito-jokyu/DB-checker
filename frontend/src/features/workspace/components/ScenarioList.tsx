import { Button } from "@/components/ui/button";
import type { workspaceService } from "@/features/workspace/services/workspace";

type Scenario = Awaited<
  ReturnType<typeof workspaceService.listScenarios>
>[number];

export function ScenarioList({
  scenarios,
  selectedId,
  onCreate,
  onSelect,
}: {
  scenarios: Scenario[];
  selectedId?: string;
  onCreate: () => void;
  onSelect: (id: string) => void;
}) {
  return (
    <aside className="rounded-xl border bg-card p-4 shadow-sm">
      <h2 className="text-[17px] font-bold">保存済みシナリオ</h2>
      <p className="mt-1 text-xs leading-5 text-muted-foreground">
        何度でも読み込み・実行・複製できます。
      </p>
      <Button className="mt-3 w-full" onClick={onCreate}>
        新規シナリオ
      </Button>
      {scenarios.length === 0 ? (
        <p className="mt-3 text-sm text-muted-foreground">
          シナリオがありません。
        </p>
      ) : (
        <div
          aria-label="保存済みシナリオ一覧"
          className="mt-3 space-y-2"
          role="list"
        >
          {scenarios.map((scenario) => (
            <div key={scenario.id} role="listitem">
              <button
                aria-current={scenario.id === selectedId ? "true" : undefined}
                className={`w-full rounded-lg border p-3 text-left transition-colors hover:bg-muted/50 ${scenario.id === selectedId ? "border-2 border-primary bg-primary/5" : ""}`}
                onClick={() => onSelect(scenario.id)}
                type="button"
              >
                <b>{scenario.name}</b>
                <span className="block text-xs text-muted-foreground">
                  主対象: {scenario.primaryTable}
                </span>
                <span className="mt-1 block text-xs text-muted-foreground">
                  更新: {scenario.updatedAt}
                </span>
              </button>
            </div>
          ))}
        </div>
      )}
    </aside>
  );
}
