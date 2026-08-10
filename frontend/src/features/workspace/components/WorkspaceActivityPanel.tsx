import { useRef, useState } from "react";

import { RunPanel } from "./RunPanel";
import { RunResult } from "./RunResults";
import { WorkspaceSqlPanel } from "./WorkspaceSqlPanel";

const tabs = ["run", "sql", "plan"] as const;
type Tab = (typeof tabs)[number];
const labels: Record<Tab, string> = {
  run: "負荷検証",
  sql: "通常SQL",
  plan: "実行計画",
};

export function WorkspaceActivityPanel(props: {
  canceling: boolean;
  onCancel: () => void;
  onExecute: () => void;
  onExplain: () => void;
  onSQLChange: (value: string) => void;
  onStart: () => void;
  plan?: Parameters<typeof WorkspaceSqlPanel>[0]["plan"];
  run?: Parameters<typeof RunPanel>[0]["run"];
  runResult?: Parameters<typeof RunResult>[0]["result"];
  sql: string;
  sqlResult?: Parameters<typeof WorkspaceSqlPanel>[0]["sqlResult"];
  starting: boolean;
}) {
  const [activeTab, setActiveTab] = useState<Tab>("run");
  const refs = useRef<Array<HTMLButtonElement | null>>([]);
  const select = (tab: Tab, focus = false) => {
    setActiveTab(tab);
    if (focus) refs.current[tabs.indexOf(tab)]?.focus();
  };
  return (
    <aside className="rounded-xl border bg-card p-4 shadow-sm">
      <h2 className="text-[17px] font-bold">実行・結果・SQL</h2>
      <div
        className="mt-3 flex gap-4 overflow-x-auto border-b"
        role="tablist"
        aria-label="実行操作"
      >
        {tabs.map((tab, index) => (
          <button
            aria-controls={`activity-${tab}`}
            aria-selected={activeTab === tab}
            className={`shrink-0 border-b-[3px] px-0 py-2 text-sm ${activeTab === tab ? "border-primary font-semibold text-primary" : "border-transparent text-muted-foreground hover:text-foreground"}`}
            id={`activity-${tab}-tab`}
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
        aria-labelledby={`activity-${activeTab}-tab`}
        className="pt-3"
        id={`activity-${activeTab}`}
        role="tabpanel"
      >
        {activeTab === "run" ? (
          <>
            <RunPanel
              canceling={props.canceling}
              onCancel={props.onCancel}
              onStart={props.onStart}
              run={props.run}
              starting={props.starting}
            />
            {props.runResult ? <RunResult result={props.runResult} /> : null}
          </>
        ) : null}
        {activeTab === "sql" ? (
          <WorkspaceSqlPanel
            onExecute={props.onExecute}
            onExplain={props.onExplain}
            onSQLChange={props.onSQLChange}
            sql={props.sql}
            sqlResult={props.sqlResult}
          />
        ) : null}
        {activeTab === "plan" ? (
          props.plan ? (
            <WorkspaceSqlPanel plan={props.plan} />
          ) : (
            <section
              aria-label="実行計画の空状態"
              className="rounded-lg border border-dashed bg-muted/20 p-4 text-sm"
            >
              <h3 className="font-semibold">実行計画はありません</h3>
              <p className="mt-1 text-muted-foreground">
                通常SQLでEXPLAINを実行すると計画を表示します。
              </p>
            </section>
          )
        ) : null}
      </div>
    </aside>
  );
}
