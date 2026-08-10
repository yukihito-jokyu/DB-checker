import type { wails } from "@wails/go/models";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { workspaceService } from "@/features/workspace/services/workspace";

export function ScenarioEditor({
  scenarioId,
  onSaved,
  onDraftChanged,
}: {
  scenarioId: string;
  onSaved: (id: string) => void;
  onDraftChanged: (draft?: wails.VerificationScenarioDraftRequest) => void;
}) {
  const [draft, setDraft] = useState<wails.VerificationScenarioResponse>();
  const [definition, setDefinition] = useState("{}");
  const [error, setError] = useState<string>();
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    onDraftChanged(undefined);
    void workspaceService
      .getScenario(scenarioId)
      .then((value) => {
        setDraft(value);
        setDefinition(JSON.stringify(value.definition, null, 2));
      })
      .catch(() => setError("設定を読み込めませんでした"));
  }, [onDraftChanged, scenarioId]);
  const changed = (
    next: wails.VerificationScenarioResponse,
    nextDefinition: string,
  ) => {
    setDraft(next);
    setDefinition(nextDefinition);
    try {
      onDraftChanged({
        name: next.name,
        primaryTable: next.primaryTable,
        definition: JSON.parse(nextDefinition),
      });
      setError(undefined);
    } catch {
      onDraftChanged(undefined);
      setError("シナリオ定義は JSON 形式で入力してください");
    }
  };
  if (!draft) return <p className="mt-2 text-sm">設定を読み込んでいます…</p>;
  return (
    <div className="mt-3 grid gap-3 rounded-lg border bg-muted/20 p-3">
      <label className="grid gap-1 text-xs">
        名前
        <input
          className="rounded border bg-background p-2 text-sm"
          value={draft.name}
          onChange={(event) =>
            changed({ ...draft, name: event.target.value }, definition)
          }
        />
      </label>
      <label className="grid gap-1 text-xs">
        主対象
        <input
          className="rounded border bg-background p-2 text-sm"
          value={draft.primaryTable}
          onChange={(event) =>
            changed({ ...draft, primaryTable: event.target.value }, definition)
          }
        />
      </label>
      <label className="grid gap-1 text-xs">
        既存契約の詳細定義（JSON）
        <textarea
          aria-label="シナリオ定義"
          className="min-h-40 rounded border border-slate-800 bg-slate-950 p-3 font-mono text-xs leading-5 text-slate-100"
          value={definition}
          onChange={(event) => changed(draft, event.target.value)}
        />
      </label>
      {error ? <p className="text-sm text-destructive">{error}</p> : null}
      <Button
        disabled={Boolean(error) || saving}
        onClick={async () => {
          try {
            const parsedDefinition: Record<string, unknown> =
              JSON.parse(definition);
            setSaving(true);
            const value = await workspaceService.updateScenario({
              scenarioId,
              name: draft.name,
              primaryTable: draft.primaryTable,
              definition: parsedDefinition,
            });
            onSaved(value.id);
          } catch {
            setError(
              "シナリオを保存できませんでした。JSON 形式も確認してください",
            );
          } finally {
            setSaving(false);
          }
        }}
      >
        {saving ? "保存中…" : "変更を保存"}
      </Button>
    </div>
  );
}
