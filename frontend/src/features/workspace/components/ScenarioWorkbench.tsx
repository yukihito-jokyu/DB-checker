import { useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import type { workspaceService } from "@/features/workspace/services/workspace";
import { RunHistory } from "./RunHistory";
import { PreviewResult } from "./RunResults";
import { ScenarioEditor } from "./ScenarioEditor";

const tabs = ["settings", "history", "data"] as const;
type Tab = (typeof tabs)[number];
const labels: Record<Tab, string> = {
  settings: "シナリオ設定",
  history: "実行履歴",
  data: "データモード",
};
type Scenario = Awaited<
  ReturnType<typeof workspaceService.listScenarios>
>[number];

export function ScenarioWorkbench({
  historyVersion,
  mode,
  onDelete,
  onDuplicate,
  onEnter,
  onOpenRun,
  onPreview,
  onSaved,
  onDraftChanged,
  preview,
  scenario,
}: {
  historyVersion: number;
  mode?: string;
  onDelete: () => void;
  onDraftChanged: Parameters<typeof ScenarioEditor>[0]["onDraftChanged"];
  onDuplicate: () => void;
  onEnter: () => void;
  onOpenRun: (id: string) => void;
  onPreview: () => void;
  onSaved: Parameters<typeof ScenarioEditor>[0]["onSaved"];
  preview?: Parameters<typeof PreviewResult>[0]["preview"];
  scenario?: Scenario;
}) {
  const [activeTab, setActiveTab] = useState<Tab>("settings");
  const refs = useRef<Array<HTMLButtonElement | null>>([]);
  if (!scenario)
    return (
      <section className="rounded-xl border bg-card p-4 shadow-sm">
        <h2 className="font-bold">シナリオを選択</h2>
        <p className="mt-2 text-sm text-muted-foreground">
          左の一覧からシナリオを選択してください。
        </p>
      </section>
    );
  const select = (tab: Tab, focus = false) => {
    setActiveTab(tab);
    if (focus) refs.current[tabs.indexOf(tab)]?.focus();
  };
  return (
    <section className="rounded-xl border bg-card p-4 shadow-sm">
      <h2 className="text-[17px] font-bold">{scenario.name}</h2>
      <p className="mt-1 text-xs text-muted-foreground">
        条件を変更して保存すれば、いつでも同じ条件で再実行できます。
      </p>
      <div
        className="mt-3 flex gap-4 overflow-x-auto border-b"
        role="tablist"
        aria-label="シナリオ操作"
      >
        {tabs.map((tab, index) => (
          <button
            aria-controls={`scenario-${scenario.id}-${tab}`}
            aria-selected={activeTab === tab}
            className={`shrink-0 border-b-[3px] px-0 py-2 text-sm ${activeTab === tab ? "border-primary font-semibold text-primary" : "border-transparent text-muted-foreground hover:text-foreground"}`}
            id={`scenario-${scenario.id}-${tab}-tab`}
            key={tab}
            onClick={() => select(tab)}
            onKeyDown={(event) => {
              let next: number | undefined;
              if (event.key === "ArrowRight") next = (index + 1) % tabs.length;
              if (event.key === "ArrowLeft")
                next = (index - 1 + tabs.length) % tabs.length;
              if (event.key === "Home") next = 0;
              if (event.key === "End") next = tabs.length - 1;
              if (next !== undefined) {
                event.preventDefault();
                select(tabs[next], true);
              }
            }}
            ref={(element) => {
              refs.current[index] = element;
            }}
            role="tab"
            tabIndex={activeTab === tab ? 0 : -1}
            type="button"
          >
            {labels[tab]}
          </button>
        ))}
      </div>
      <div
        aria-labelledby={`scenario-${scenario.id}-${activeTab}-tab`}
        className="pt-4"
        id={`scenario-${scenario.id}-${activeTab}`}
        role="tabpanel"
      >
        <div hidden={activeTab !== "settings"}>
          <ScenarioEditor
            scenarioId={scenario.id}
            onDraftChanged={onDraftChanged}
            onSaved={onSaved}
          />
          <div className="mt-4 flex flex-wrap gap-2">
            <Button onClick={onEnter}>検証データで開く</Button>
            <Button variant="outline" onClick={onDuplicate}>
              複製
            </Button>
            <Button variant="outline" onClick={onPreview}>
              投入プレビュー
            </Button>
            <Button variant="destructive" onClick={onDelete}>
              削除
            </Button>
          </div>
          {preview ? <PreviewResult preview={preview} /> : null}
        </div>
        <div hidden={activeTab !== "history"}>
          <RunHistory
            key={`${scenario.id}-${historyVersion}`}
            scenarioId={scenario.id}
            onOpen={onOpenRun}
          />
        </div>
        <div hidden={activeTab !== "data"}>
          <div className="rounded-lg border bg-muted/30 p-3 text-sm">
            <p className="font-medium">
              現在: {mode === "test" ? "検証データ" : "通常データ"}
            </p>
            <p className="mt-1 text-muted-foreground">
              検証データは、選択した保存済みシナリオの条件で投入・計測します。
            </p>
          </div>
        </div>
      </div>
    </section>
  );
}
