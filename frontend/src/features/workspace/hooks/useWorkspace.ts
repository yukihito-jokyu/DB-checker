import type { wails } from "@wails/go/models";
import { useCallback, useEffect, useMemo, useState } from "react";

import { useRunMonitor } from "@/features/workspace/hooks/useRunMonitor";
import { workspaceService } from "@/features/workspace/services/workspace";
import type { RunState } from "@/features/workspace/types";
import { AppError } from "@/lib/appResponse";

type WorkspaceLoadState = "loading" | "success" | "error";

export type CreateScenarioResult =
  | { ok: true }
  | { ok: false; message: string };

/** ワークスペースの取得状態と操作を管理する。 */
export function useWorkspace() {
  const [scenarios, setScenarios] = useState<
    Awaited<ReturnType<typeof workspaceService.listScenarios>>
  >([]);
  const [selectedId, setSelectedId] = useState<string>();
  const [workspace, setWorkspace] =
    useState<Awaited<ReturnType<typeof workspaceService.getWorkspace>>>();
  const [run, setRun] = useState<RunState>();
  const [runResult, setRunResult] = useState<wails.VerificationRunResponse>();
  const [preview, setPreview] =
    useState<wails.VerificationRunPreviewResponse>();
  const [draft, setDraft] = useState<wails.VerificationScenarioDraftRequest>();
  const [sqlResult, setSQLResult] = useState<wails.SQLExecutionResponse>();
  const [plan, setPlan] = useState<wails.ExecutionPlanResponse>();
  const [historyVersion, setHistoryVersion] = useState(0);
  const [sql, setSQL] = useState("SELECT * FROM ");
  const [message, setMessage] = useState<string>();
  const [loadState, setLoadState] = useState<WorkspaceLoadState>("loading");
  const [loadError, setLoadError] = useState<string>();

  const reload = useCallback(async () => {
    setLoadState("loading");
    setLoadError(undefined);
    try {
      const [nextWorkspace, nextScenarios] = await Promise.all([
        workspaceService.getWorkspace(),
        workspaceService.listScenarios(),
      ]);
      setWorkspace(nextWorkspace);
      setScenarios(nextScenarios);
      setSelectedId(
        (current) =>
          current ?? nextWorkspace.scenarioId ?? nextScenarios[0]?.id,
      );
      setLoadState("success");
      return nextWorkspace;
    } catch {
      setLoadState("error");
      setLoadError("ワークスペースを読み込めませんでした");
      return undefined;
    }
  }, []);

  const onFinal = useCallback((result: wails.VerificationRunResponse) => {
    setRunResult(result);
    setHistoryVersion((value) => value + 1);
  }, []);
  const monitor = useRunMonitor({
    onRun: setRun,
    onFinal,
    onMessage: setMessage,
  });

  useEffect(() => {
    void reload().then((current) => {
      if (current?.runId && current.runState)
        monitor.resume(current.runId, current.runState);
    });
  }, [monitor.resume, reload]);

  const selected = useMemo(
    () => scenarios.find((scenario) => scenario.id === selectedId),
    [scenarios, selectedId],
  );
  const refreshFinalRun = useCallback(async (runId: string) => {
    const result = await workspaceService.getRun(runId);
    setRunResult(result);
    setRun({ runId, state: result.state });
    setHistoryVersion((value) => value + 1);
  }, []);
  const previewDraft = useCallback(() => {
    if (!selected) return;
    const request = draft
      ? { scenarioId: "", draft }
      : { scenarioId: selected.id };
    void workspaceService
      .preview(request)
      .then(setPreview)
      .catch(() => setMessage("投入プレビューを取得できませんでした"));
  }, [draft, selected]);
  const enter = useCallback(
    (scenarioId: string) =>
      workspaceService
        .enter(scenarioId)
        .then(setWorkspace)
        .catch(() => setMessage("検証データを開けませんでした")),
    [],
  );
  const exit = useCallback(async () => {
    try {
      setWorkspace(await workspaceService.exit());
      return true;
    } catch {
      setMessage("通常データへ戻せませんでした");
      return false;
    }
  }, []);
  const duplicate = useCallback(
    (scenarioId: string) =>
      workspaceService
        .duplicateScenario(scenarioId)
        .then((copy) => {
          setSelectedId(copy.id);
          return reload();
        })
        .catch(() => setMessage("シナリオを複製できませんでした")),
    [reload],
  );
  const create = useCallback(
    (input: Parameters<typeof workspaceService.createScenario>[0]) =>
      workspaceService
        .createScenario(input)
        .then((created) => {
          setSelectedId(created.id);
          return reload().then((): CreateScenarioResult => ({ ok: true }));
        })
        .catch((error: unknown): CreateScenarioResult => {
          const message =
            error instanceof AppError
              ? error.code === "VALIDATION_FAILED"
                ? `シナリオ定義を検証できませんでした: ${error.message}`
                : error.message
              : "シナリオを作成できませんでした";
          return { ok: false, message };
        }),
    [reload],
  );
  const remove = useCallback(
    (scenarioId: string) =>
      workspaceService
        .deleteScenario(scenarioId, true)
        .then(() => {
          setSelectedId(undefined);
          return reload();
        })
        .catch(() => setMessage("シナリオを削除できませんでした")),
    [reload],
  );
  const executeSQL = useCallback(
    () =>
      workspaceService
        .executeSQL(sql)
        .then((value) => {
          setSQLResult(value);
          setPlan(undefined);
        })
        .catch(() => setMessage("SQL を実行できませんでした")),
    [sql],
  );
  const explainSQL = useCallback(
    () =>
      workspaceService
        .explainSQL(sql)
        .then((value) => {
          setPlan(value);
          setSQLResult(undefined);
        })
        .catch(() => setMessage("実行計画を取得できませんでした")),
    [sql],
  );

  return {
    draft,
    create,
    duplicate,
    enter,
    exit,
    executeSQL,
    explainSQL,
    historyVersion,
    loadError,
    loadState,
    message,
    monitor,
    plan,
    preview,
    previewDraft,
    refreshFinalRun,
    reload,
    remove,
    run,
    runResult,
    scenarios,
    selected,
    selectedId,
    setDraft,
    setMessage,
    setSelectedId,
    setSQL,
    sql,
    sqlResult,
    workspace,
  };
}
