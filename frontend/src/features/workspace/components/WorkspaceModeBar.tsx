import { Button } from "@/components/ui/button";

export function WorkspaceModeBar({
  disabled,
  exiting,
  mode,
  onExit,
  workspaceName,
}: {
  disabled: boolean;
  exiting: boolean;
  mode?: string;
  onExit: () => void;
  workspaceName?: string;
}) {
  const testMode = mode === "test";
  return (
    <section
      className="mb-3 flex flex-wrap items-center gap-2 rounded-lg border bg-card p-1.5 shadow-sm"
      aria-live="polite"
    >
      <span className="rounded-md px-2 py-1.5 text-sm text-muted-foreground">
        通常データ
      </span>
      <span
        className={`rounded-md px-2 py-1.5 text-sm ${testMode ? "bg-primary/10 font-semibold text-primary" : "text-muted-foreground"}`}
      >
        検証データ{testMode && workspaceName ? `：${workspaceName}` : ""}
      </span>
      <span className="px-1 text-xs text-muted-foreground">
        検証中は保存済みシナリオのデータだけを表示します
      </span>
      {testMode ? (
        <Button
          className="ml-auto"
          disabled={disabled}
          size="sm"
          variant="outline"
          onClick={onExit}
        >
          {exiting ? "通常データへ戻しています…" : "通常データへ戻す"}
        </Button>
      ) : null}
    </section>
  );
}
