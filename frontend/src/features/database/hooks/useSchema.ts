import { type Node, useNodesState } from "@xyflow/react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import {
  getDatabaseSchema,
  getTableDetails,
  getTableStatistics,
  getTableStructure,
  loadFlowState,
  saveFlowState,
} from "@/features/database/services/database";
import { AppError } from "@/lib/appResponse";

type Details = Awaited<ReturnType<typeof getTableDetails>>;
type SchemaLoadError = {
  description: string;
  title: string;
};

function toSchemaLoadError(error: unknown): SchemaLoadError {
  if (error instanceof AppError && error.code === "PROFILE_NOT_FOUND") {
    return {
      title: "接続先が選択されていません",
      description:
        "接続先画面で、スキーマを閲覧する接続プロファイルを選択してください。",
    };
  }

  return {
    title: "スキーマを取得できませんでした",
    description:
      "接続先のホスト、ポート、データベース名と、データベースが稼働していることを確認してから再試行してください。",
  };
}

/** スキーマ閲覧の取得状態、Flow状態、テーブル詳細を管理する。 */
export function useSchema() {
  const [schema, setSchema] =
    useState<Awaited<ReturnType<typeof getDatabaseSchema>>>();
  const [nodes, setNodes, onNodesChange] = useNodesState<Node>([]);
  const [selectedTable, setSelectedTable] = useState<string>();
  const [details, setDetails] = useState<Details>();
  const [loadState, setLoadState] = useState<"loading" | "success" | "error">(
    "loading",
  );
  const [loadError, setLoadError] = useState<SchemaLoadError>();
  const [search, setSearch] = useState("");
  const [message, setMessage] = useState<string>();
  const detailRequestVersion = useRef(0);

  const load = useCallback(async () => {
    setLoadState("loading");
    setLoadError(undefined);
    setMessage(undefined);
    try {
      const databaseSchema = await getDatabaseSchema();
      let flow: Awaited<ReturnType<typeof loadFlowState>> | undefined;
      try {
        flow = await loadFlowState();
      } catch {
        setMessage(
          "保存済みレイアウトを復元できなかったため、初期配置で表示しています。",
        );
      }
      setSchema(databaseSchema);
      setNodes(
        databaseSchema.tables.map((table, index) => ({
          id: table.name,
          position: flow?.tableStates?.[table.name] ?? {
            x: (index % 3) * 230,
            y: Math.floor(index / 3) * 160,
          },
          data: { label: table.name },
        })),
      );
      setLoadState("success");
      return databaseSchema;
    } catch (error) {
      setLoadError(toSchemaLoadError(error));
      setLoadState("error");
    }
  }, [setNodes]);
  const loadDetails = useCallback(async (table: string) => {
    const requestVersion = ++detailRequestVersion.current;
    setDetails(undefined);
    try {
      const nextDetails = await getTableDetails(table);
      if (requestVersion === detailRequestVersion.current)
        setDetails(nextDetails);
    } catch {
      if (requestVersion === detailRequestVersion.current)
        setMessage("テーブル詳細を取得できませんでした。");
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);
  useEffect(() => {
    if (selectedTable) void loadDetails(selectedTable);
  }, [loadDetails, selectedTable]);

  const visibleNodes = useMemo(
    () =>
      nodes.filter((node) =>
        node.id.toLowerCase().includes(search.toLowerCase()),
      ),
    [nodes, search],
  );
  const edges = useMemo(
    () =>
      (schema?.foreignKeys ?? []).map((foreignKey, index) => ({
        id: `${foreignKey.name}-${index}`,
        source: foreignKey.fromTable,
        target: foreignKey.toTable,
        label: foreignKey.name,
      })),
    [schema],
  );
  const reloadSchema = useCallback(async () => {
    const databaseSchema = await load();
    if (
      selectedTable &&
      databaseSchema?.tables.some((table) => table.name === selectedTable)
    )
      void loadDetails(selectedTable);
  }, [load, loadDetails, selectedTable]);
  const saveNodes = useCallback(() => {
    void saveFlowState(
      Object.fromEntries(
        nodes.map((node) => [
          node.id,
          { x: node.position.x, y: node.position.y, expanded: true },
        ]),
      ),
    ).catch(() => setMessage("レイアウトを保存できませんでした。"));
  }, [nodes]);
  const retryStructure = useCallback(async () => {
    if (!selectedTable || !details) return;
    try {
      const structure = await getTableStructure(selectedTable);
      setDetails({
        ...details,
        structure: { status: "fulfilled", value: structure },
      });
    } catch {
      setMessage("構造を再取得できませんでした。");
    }
  }, [details, selectedTable]);
  const retryStatistics = useCallback(async () => {
    if (!selectedTable || !details) return;
    try {
      const statistics = await getTableStatistics(selectedTable);
      setDetails({
        ...details,
        statistics: { status: "fulfilled", value: statistics },
      });
    } catch {
      setMessage("統計を再取得できませんでした。");
    }
  }, [details, selectedTable]);

  return {
    details,
    edges,
    load,
    loadError,
    loadState,
    message,
    onNodesChange,
    reloadSchema,
    retryStatistics,
    retryStructure,
    saveNodes,
    schema,
    search,
    selectedTable,
    setSearch,
    setSelectedTable,
    visibleNodes,
  };
}
