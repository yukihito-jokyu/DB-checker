import { useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import type { getTableDetails } from "@/features/database/services/database";
import { DataRows } from "./DataRows";

type Details = Awaited<ReturnType<typeof getTableDetails>>;
const failed = <T,>(result: PromiseSettledResult<T>) =>
  result.status === "rejected";
const tabs = ["structure", "statistics", "data"] as const;
type Tab = (typeof tabs)[number];
const labels: Record<Tab, string> = {
  structure: "構造",
  statistics: "統計",
  data: "データ",
};

export function TableDetails({
  details,
  table,
  onRetryStructure,
  onRetryStatistics,
}: {
  details?: Details;
  table: string;
  onRetryStructure: () => void;
  onRetryStatistics: () => Promise<void>;
}) {
  const [activeTab, setActiveTab] = useState<Tab>("structure");
  const tabRefs = useRef<Array<HTMLButtonElement | null>>([]);

  const selectTab = (next: Tab, focus = false) => {
    setActiveTab(next);
    if (focus) tabRefs.current[tabs.indexOf(next)]?.focus();
  };

  if (!details)
    return (
      <p role="status" className="mt-3">
        テーブル詳細を読み込んでいます…
      </p>
    );
  return (
    <div className="mt-2 text-sm">
      <div
        aria-label="テーブル詳細"
        className="flex gap-4 overflow-x-auto border-b"
        role="tablist"
      >
        {tabs.map((tab, index) => (
          <button
            aria-controls={`table-${table}-${tab}`}
            aria-selected={activeTab === tab}
            className={`shrink-0 border-b-[3px] px-0 py-2 text-sm ${activeTab === tab ? "border-primary font-semibold text-primary" : "border-transparent text-muted-foreground hover:text-foreground"}`}
            id={`table-${table}-${tab}-tab`}
            key={tab}
            onClick={() => selectTab(tab)}
            onKeyDown={(event) => {
              let nextIndex: number | undefined;
              if (event.key === "ArrowRight")
                nextIndex = (index + 1) % tabs.length;
              if (event.key === "ArrowLeft")
                nextIndex = (index - 1 + tabs.length) % tabs.length;
              if (event.key === "Home") nextIndex = 0;
              if (event.key === "End") nextIndex = tabs.length - 1;
              if (nextIndex !== undefined) {
                event.preventDefault();
                selectTab(tabs[nextIndex], true);
              }
            }}
            ref={(element) => {
              tabRefs.current[index] = element;
            }}
            role="tab"
            tabIndex={activeTab === tab ? 0 : -1}
            type="button"
          >
            {labels[tab]}
          </button>
        ))}
      </div>
      <section
        aria-labelledby={`table-${table}-${activeTab}-tab`}
        className="pt-3"
        id={`table-${table}-${activeTab}`}
        role="tabpanel"
      >
        {activeTab === "structure" ? (
          failed(details.structure) ? (
            <p className="text-destructive">
              構造を取得できませんでした{" "}
              <Button
                aria-label="構造を再試行"
                size="sm"
                variant="outline"
                onClick={onRetryStructure}
              >
                再試行
              </Button>
            </p>
          ) : (
            <Structure details={details.structure.value} />
          )
        ) : null}
        {activeTab === "statistics" ? (
          failed(details.statistics) ? (
            <p className="text-destructive">
              統計を取得できませんでした{" "}
              <Button
                aria-label="統計を再試行"
                size="sm"
                variant="outline"
                onClick={() => void onRetryStatistics()}
              >
                再試行
              </Button>
            </p>
          ) : (
            <Statistics details={details.statistics.value} />
          )
        ) : null}
        {activeTab === "data" ? (
          failed(details.rows) ? (
            <p className="text-destructive">データを取得できませんでした</p>
          ) : (
            <DataRows
              table={table}
              structure={
                failed(details.structure)
                  ? undefined
                  : details.structure.value.table
              }
              initial={details.rows.value}
              onRowsChanged={onRetryStatistics}
            />
          )
        ) : null}
      </section>
    </div>
  );
}

function Structure({
  details,
}: {
  details: Extract<Details["structure"], { status: "fulfilled" }>["value"];
}) {
  return (
    <div className="space-y-4">
      <section>
        <h3 className="text-sm font-semibold">カラム・制約</h3>
        <div className="mt-2 overflow-x-auto rounded-lg border border-border bg-muted/20">
          <table className="w-full text-left text-xs">
            <tbody>
              {details.table.columns.map((column) => (
                <tr className="border-b last:border-0" key={column.name}>
                  <th className="px-3 py-2 font-medium">{column.name}</th>
                  <td className="px-2 py-2 text-muted-foreground">
                    {column.dataType}
                  </td>
                  <td className="px-3 py-2 text-muted-foreground">
                    {[
                      column.isPrimaryKey && "PK",
                      column.isForeignKey && "FK",
                      column.isUnique && "UNIQUE",
                      !column.nullable && "NOT NULL",
                      column.isGenerated && "生成列",
                      column.defaultValue && `default: ${column.defaultValue}`,
                    ]
                      .filter(Boolean)
                      .join(" / ") || "—"}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>
      {details.foreignKeys.length > 0 || details.indexes.length > 0 ? (
        <section>
          <h3 className="text-sm font-semibold">外部キー・インデックス</h3>
          <div className="mt-2 space-y-2 rounded-lg border border-border bg-muted/20 p-3 text-xs">
            {details.foreignKeys.map((foreignKey) => (
              <p key={foreignKey.name}>
                <span className="font-medium">{foreignKey.name}</span> ·{" "}
                {foreignKey.fromColumns.join(", ")} → {foreignKey.toTable}.
                {foreignKey.toColumns.join(", ")}
              </p>
            ))}
            {details.indexes.map((index) => (
              <p key={index.name}>
                <span className="font-medium">{index.name}</span> ·{" "}
                {index.columns.join(", ")} {index.unique ? "· UNIQUE" : ""}{" "}
                {index.kind ? `· ${index.kind}` : ""}
              </p>
            ))}
          </div>
        </section>
      ) : null}
    </div>
  );
}

function Statistics({
  details,
}: {
  details: Extract<Details["statistics"], { status: "fulfilled" }>["value"];
}) {
  return (
    <div className="space-y-4">
      <p className="text-xs text-muted-foreground">
        {details.collectedAt
          ? `取得完了 · ${details.collectedAt}`
          : "統計を取得済み"}{" "}
        · {details.status}
      </p>
      <div className="grid grid-cols-2 gap-2">
        <StatCard label="総行数" value={details.rowCount.value ?? "取得中"} />
        <StatCard label="総カラム数" value={details.columnCount} />
      </div>
      {details.columns.length > 0 ? (
        <section>
          <h3 className="text-sm font-semibold">カラム統計</h3>
          <div className="mt-2 overflow-x-auto rounded-lg border border-border bg-muted/20">
            <table className="w-full text-left text-xs">
              <thead className="text-muted-foreground">
                <tr>
                  <th className="px-3 py-2">カラム</th>
                  <th className="px-2 py-2">NULL</th>
                  <th className="px-2 py-2">distinct</th>
                  <th className="px-3 py-2">最小 / 最大</th>
                </tr>
              </thead>
              <tbody>
                {details.columns.map((column) => (
                  <tr className="border-t" key={column.name}>
                    <th className="px-3 py-2 font-medium">{column.name}</th>
                    <td className="px-2 py-2">
                      {column.nullCount.value ?? "—"}
                    </td>
                    <td className="px-2 py-2">
                      {column.distinctCount.value ?? "—"}
                    </td>
                    <td className="px-3 py-2">
                      {column.min.value ?? "—"} / {column.max.value ?? "—"}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      ) : null}
      {details.foreignKeys.length > 0 ? (
        <section>
          <h3 className="text-sm font-semibold">外部キー統計</h3>
          <div className="mt-2 space-y-2 rounded-lg border border-border bg-muted/20 p-3 text-xs">
            {details.foreignKeys.map((foreignKey) => (
              <p key={foreignKey.name}>
                <span className="font-medium">{foreignKey.name}</span> ·{" "}
                {foreignKey.toTable} 参照{" "}
                {foreignKey.referencedRowCount.value ?? "—"} / 未参照{" "}
                {foreignKey.missingReferenceCount.value ?? "—"}
              </p>
            ))}
          </div>
        </section>
      ) : null}
    </div>
  );
}

function StatCard({ label, value }: { label: string; value: string | number }) {
  return (
    <div className="rounded-lg border bg-card p-3 shadow-sm">
      <p className="text-xs text-muted-foreground">{label}</p>
      <p className="mt-1 text-xl font-bold">{value}</p>
    </div>
  );
}
