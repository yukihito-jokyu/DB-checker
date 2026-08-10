import { useState } from "react";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import type { ScenarioDefinition } from "@/features/workspace/services/workspace";
import { ScenarioList } from "./ScenarioList";

type Scenario = Parameters<typeof ScenarioList>[0]["scenarios"][number];

export function ScenarioLibrary({
  onCreate,
  onSelect,
  scenarios,
  selectedId,
}: {
  onCreate: (input: {
    name: string;
    primaryTable: string;
    definition: ScenarioDefinition;
  }) => Promise<{ ok: boolean; message?: string }>;
  onSelect: (id: string) => void;
  scenarios: Scenario[];
  selectedId?: string;
}) {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [primaryTable, setPrimaryTable] = useState("");
  const [definition, setDefinition] = useState("");
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState<string>();
  const definitionError = validateDefinition(definition);
  const submit = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!name.trim() || !primaryTable.trim() || definitionError) {
      setError(definitionError);
      return;
    }
    setCreating(true);
    try {
      const result = await onCreate({
        name: name.trim(),
        primaryTable: primaryTable.trim(),
        definition: JSON.parse(definition) as ScenarioDefinition,
      });
      if (result.ok) {
        setOpen(false);
        setName("");
        setPrimaryTable("");
        setDefinition("");
        setError(undefined);
      } else {
        setError(result.message ?? "シナリオを作成できませんでした");
      }
    } finally {
      setCreating(false);
    }
  };
  return (
    <>
      <ScenarioList
        scenarios={scenarios}
        selectedId={selectedId}
        onCreate={() => setOpen(true)}
        onSelect={onSelect}
      />
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <form onSubmit={(event) => void submit(event)}>
            <DialogHeader>
              <DialogTitle>新規シナリオ</DialogTitle>
              <DialogDescription>
                名前、主対象テーブル、既存契約に沿ったシナリオ定義を入力してください。
              </DialogDescription>
            </DialogHeader>
            <div className="mt-4 grid gap-3">
              <label className="grid gap-1" htmlFor="scenario-name">
                シナリオ名
                <input
                  autoFocus
                  className="rounded border p-2"
                  id="scenario-name"
                  required
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                />
              </label>
              <label className="grid gap-1" htmlFor="scenario-primary-table">
                主対象テーブル
                <input
                  className="rounded border p-2"
                  id="scenario-primary-table"
                  required
                  value={primaryTable}
                  onChange={(event) => {
                    setPrimaryTable(event.target.value);
                    setError(undefined);
                  }}
                />
              </label>
              <label className="grid gap-1" htmlFor="scenario-definition">
                シナリオ定義（JSON）
                <textarea
                  aria-describedby={
                    error || definitionError
                      ? "scenario-definition-error"
                      : undefined
                  }
                  aria-invalid={Boolean(error || definitionError)}
                  className="min-h-40 rounded border p-2 font-mono text-xs"
                  id="scenario-definition"
                  required
                  value={definition}
                  onChange={(event) => {
                    setDefinition(event.target.value);
                    setError(undefined);
                  }}
                />
              </label>
              {error || definitionError ? (
                <p
                  className="text-sm text-destructive"
                  id="scenario-definition-error"
                >
                  {error ?? definitionError}
                </p>
              ) : null}
            </div>
            <DialogFooter className="mt-5">
              <Button
                disabled={creating || Boolean(definitionError)}
                type="submit"
              >
                {creating ? "作成中…" : "作成する"}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </>
  );
}

function validateDefinition(value: string): string | undefined {
  if (!value.trim()) return "シナリオ定義を JSON 形式で入力してください";
  try {
    const parsed: unknown = JSON.parse(value);
    if (!parsed || Array.isArray(parsed) || typeof parsed !== "object")
      return "シナリオ定義は JSON オブジェクトで入力してください";
    return undefined;
  } catch {
    return "シナリオ定義は JSON 形式で入力してください";
  }
}
