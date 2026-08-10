import type { wails } from "@wails/go/models";
import { useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { workspaceService } from "@/features/workspace/services/workspace";

export function RunHistory({
  scenarioId,
  onOpen,
}: {
  scenarioId: string;
  onOpen: (id: string) => void;
}) {
  const [runs, setRuns] = useState<
    Awaited<ReturnType<typeof workspaceService.listRuns>>
  >([]);
  const [selected, setSelected] = useState<string[]>([]);
  const [comparison, setComparison] =
    useState<wails.VerificationRunComparisonResponse>();
  const [error, setError] = useState<string>();
  useEffect(() => {
    void workspaceService
      .listRuns(scenarioId)
      .then(setRuns)
      .catch(() => setError("実行履歴を取得できませんでした"));
  }, [scenarioId]);
  if (error) return <p className="text-destructive">{error}</p>;
  if (runs.length === 0)
    return (
      <p className="text-sm text-muted-foreground">実行履歴はありません。</p>
    );
  return (
    <>
      <ul>
        {runs.map((item) => (
          <li key={item.runId}>
            <label>
              <input
                checked={selected.includes(item.runId)}
                onChange={() =>
                  setSelected((ids) =>
                    ids.includes(item.runId)
                      ? ids.filter((id) => id !== item.runId)
                      : [...ids, item.runId].slice(-2),
                  )
                }
                type="checkbox"
              />{" "}
              {item.runId} · {item.state}
            </label>
            <Button
              className="ml-2"
              onClick={() => onOpen(item.runId)}
              size="sm"
              variant="outline"
            >
              結果を開く
            </Button>
          </li>
        ))}
      </ul>
      <Button
        disabled={selected.length !== 2}
        onClick={() =>
          void workspaceService
            .compareRuns(selected[0], selected[1])
            .then(setComparison)
            .catch(() => setError("実行結果を比較できませんでした"))
        }
        size="sm"
        variant="outline"
      >
        選択した2件を比較
      </Button>
      {comparison ? (
        <pre className="mt-2 overflow-auto rounded bg-muted p-2 text-xs">
          {JSON.stringify(comparison, null, 2)}
        </pre>
      ) : null}
    </>
  );
}
