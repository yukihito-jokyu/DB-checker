import type { getTableDetails } from "@/features/database/services/database";
import { TableDetails } from "./TableDetails";

type Details = Awaited<ReturnType<typeof getTableDetails>>;

export function SchemaDetailsPanel({
  details,
  onRetryStatistics,
  onRetryStructure,
  table,
}: {
  details?: Details;
  onRetryStatistics: () => Promise<void>;
  onRetryStructure: () => void;
  table?: string;
}) {
  return (
    <aside
      className="min-w-0 rounded-xl border bg-card p-4 shadow-sm"
      aria-live="polite"
    >
      <h2 className="text-[17px] font-bold">{table ?? "テーブルを選択"}</h2>
      {table ? (
        <TableDetails
          key={table}
          details={details}
          table={table}
          onRetryStatistics={onRetryStatistics}
          onRetryStructure={onRetryStructure}
        />
      ) : (
        <p className="mt-2 text-sm leading-6 text-muted-foreground">
          グラフのテーブルを選択すると、構造・統計・データを表示します。
        </p>
      )}
    </aside>
  );
}
