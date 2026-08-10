import { useCallback, useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import {
  deleteTableRow,
  insertTableRow,
  listTableRows,
  updateTableCell,
} from "@/features/database/services/database";

type Rows = Awaited<ReturnType<typeof listTableRows>>;

export function DataRows({
  table,
  structure,
  initial,
  onRowsChanged,
}: {
  table: string;
  structure?: { columns: Array<{ name: string; isPrimaryKey: boolean }> };
  initial: Rows;
  onRowsChanged: () => Promise<void>;
}) {
  const [rows, setRows] = useState(initial);
  const [page, setPage] = useState(initial.page);
  const [sort, setSort] = useState<{ column: string; direction: string }>();
  const [filter, setFilter] = useState("");
  const [error, setError] = useState<string>();
  const columns = structure?.columns ?? [];
  const reloadRows = useCallback(async () => {
    try {
      setRows(
        await listTableRows({
          table,
          page,
          sort,
          filter:
            filter && columns[0]
              ? {
                  operator: "and",
                  filters: [
                    {
                      column: columns[0].name,
                      operator: "contains",
                      values: [filter],
                    },
                  ],
                  groups: [],
                }
              : undefined,
        }),
      );
      setError(undefined);
    } catch {
      setError("データを取得できませんでした");
    }
  }, [columns, filter, page, sort, table]);
  useEffect(() => {
    void reloadRows();
  }, [reloadRows]);
  const refreshAfterMutation = async () => {
    await reloadRows();
    try {
      await onRowsChanged();
    } catch {
      setError(
        "行操作は完了しましたが、統計を更新できませんでした。統計の再試行を行ってください。",
      );
    }
  };
  const locator = (cells: (typeof rows.rows)[number]["cells"]) =>
    columns
      .filter((column) => column.isPrimaryKey)
      .map((column) => {
        const cell =
          cells[columns.findIndex((item) => item.name === column.name)];
        return {
          column: column.name,
          kind: cell?.kind ?? "value",
          value: cell?.value,
        };
      });
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap gap-2">
        <input
          aria-label="行を絞り込む"
          className="min-w-0 flex-1 rounded-md border bg-background px-3 py-2 text-sm"
          placeholder="先頭列で絞り込み"
          value={filter}
          onChange={(event) => {
            setPage(1);
            setFilter(event.target.value);
          }}
        />
        <Button
          size="sm"
          onClick={() => {
            const raw = window.prompt(
              "列名と値を JSON で入力してください",
              "{}",
            );
            if (!raw) return;
            try {
              const values = JSON.parse(raw) as Record<string, string>;
              void insertTableRow({
                table,
                values: Object.entries(values).map(([column, value]) => ({
                  column,
                  kind: "value",
                  value,
                })),
              })
                .then(refreshAfterMutation)
                .catch(() => setError("行を追加できませんでした"));
            } catch {
              setError("JSON の形式が不正です");
            }
          }}
        >
          行を追加
        </Button>
      </div>
      {error ? (
        <p className="text-destructive">
          {error}{" "}
          <Button onClick={() => void reloadRows()} size="sm" variant="outline">
            再試行
          </Button>
        </p>
      ) : null}
      <p className="text-xs text-muted-foreground">
        全 {rows.totalCount} 件 · 先頭列で絞り込み
      </p>
      <div className="overflow-auto rounded-lg border border-border bg-muted/20">
        <table className="w-full text-left text-xs">
          <thead>
            <tr className="border-b">
              {columns.map((column) => (
                <th key={column.name}>
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => {
                      setPage(1);
                      setSort({
                        column: column.name,
                        direction:
                          sort?.column === column.name &&
                          sort.direction === "asc"
                            ? "desc"
                            : "asc",
                      });
                    }}
                  >
                    {column.name}
                  </Button>
                </th>
              ))}
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {rows.rows.map((row) => (
              <tr
                className="border-b last:border-0"
                key={row.cells
                  .map((cell) => `${cell.kind}:${cell.value ?? ""}`)
                  .join("|")}
              >
                {row.cells.map((cell, cellIndex) => (
                  <td key={columns[cellIndex]?.name ?? cellIndex}>
                    <button
                      type="button"
                      onClick={() => {
                        const value = window.prompt(
                          `${columns[cellIndex]?.name} を編集`,
                          cell.value ?? "",
                        );
                        if (value === null || !columns[cellIndex]) return;
                        void updateTableCell({
                          table,
                          locator: locator(row.cells),
                          column: columns[cellIndex].name,
                          value: { kind: "value", value },
                        })
                          .then(refreshAfterMutation)
                          .catch(() => setError("セルを更新できませんでした"));
                      }}
                    >
                      {cell.value ?? cell.kind}
                    </button>
                  </td>
                ))}
                <td>
                  <Button
                    size="sm"
                    variant="destructive"
                    onClick={() => {
                      if (window.confirm("この行を削除しますか？"))
                        void deleteTableRow({
                          table,
                          locator: locator(row.cells),
                        })
                          .then(refreshAfterMutation)
                          .catch(() => setError("行を削除できませんでした"));
                    }}
                  >
                    削除
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="flex items-center justify-between gap-2 text-xs">
        <Button
          disabled={page <= 1}
          onClick={() => setPage(page - 1)}
          size="sm"
          variant="outline"
        >
          前へ
        </Button>
        <span>{page} ページ</span>
        <Button
          disabled={page * rows.pageSize >= rows.totalCount}
          onClick={() => setPage(page + 1)}
          size="sm"
          variant="outline"
        >
          次へ
        </Button>
      </div>
    </div>
  );
}
