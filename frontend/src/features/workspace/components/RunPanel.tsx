import { Button } from "@/components/ui/button";
import { isTerminalRunState, type RunState } from "../types";

export function RunPanel({
  run,
  onStart,
  onCancel,
  starting = false,
  canceling = false,
}: {
  run?: RunState;
  onStart: () => void;
  onCancel: () => void;
  starting?: boolean;
  canceling?: boolean;
}) {
  const percent = run?.progress?.total
    ? Math.round(((run.progress.completed ?? 0) / run.progress.total) * 100)
    : 0;
  return (
    <section className="mt-3 rounded-lg border bg-muted/20 p-3">
      <p className="font-medium">
        {run ? `実行 ${run.runId}: ${run.state}` : "実行待機中"}
      </p>
      {run?.progress ? (
        <>
          <div
            aria-label="実行進捗"
            aria-valuemax={run.progress.total ?? 0}
            aria-valuemin={0}
            aria-valuenow={run.progress.completed ?? 0}
            className="mt-3 h-2 overflow-hidden rounded bg-muted"
            role="progressbar"
          >
            <div
              className="h-full bg-primary"
              style={{ width: `${percent}%` }}
            />
          </div>
          <p className="mt-1 text-xs text-muted-foreground">
            {run.progress.completed ?? 0} / {run.progress.total ?? 0}
          </p>
        </>
      ) : null}
      <div className="mt-2 flex gap-2">
        <Button
          disabled={
            canceling || starting || !run || isTerminalRunState(run.state)
          }
          onClick={onCancel}
        >
          {canceling ? "中断を要求中…" : "中断"}
        </Button>
        <Button
          disabled={
            starting ||
            canceling ||
            Boolean(run && !isTerminalRunState(run.state))
          }
          onClick={onStart}
        >
          {starting ? "開始中…" : "負荷検証を開始"}
        </Button>
      </div>
    </section>
  );
}
