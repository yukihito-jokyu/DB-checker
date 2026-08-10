import { useEffect, useState } from "react";
import { useBlocker, useNavigate } from "react-router-dom";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useActiveConnectionProfile } from "@/features/connection-profiles/hooks/useActiveConnectionProfile";
import { AppWorkspaceHeader } from "@/features/database/components/AppWorkspaceHeader";
import { ScenarioLibrary } from "@/features/workspace/components/ScenarioLibrary";
import { ScenarioWorkbench } from "@/features/workspace/components/ScenarioWorkbench";
import { WorkspaceActivityPanel } from "@/features/workspace/components/WorkspaceActivityPanel";
import { WorkspaceModeBar } from "@/features/workspace/components/WorkspaceModeBar";
import { useWorkspace } from "@/features/workspace/hooks/useWorkspace";

export function WorkspacePage() {
  const navigate = useNavigate();
  const workspaceState = useWorkspace();
  const activeProfile = useActiveConnectionProfile();
  const [exiting, setExiting] = useState(false);
  const leavingBlocked = workspaceState.monitor.leavingBlocked;
  const blocker = useBlocker(leavingBlocked);
  useEffect(() => {
    if (blocker.state !== "blocked") return;
    workspaceState.setMessage(
      "実行中のため、先に中断して終端状態を確認してください",
    );
    blocker.reset();
  }, [blocker, workspaceState.setMessage]);
  useEffect(() => {
    if (!leavingBlocked) return;
    const preventUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault();
      event.returnValue = "";
    };
    window.addEventListener("beforeunload", preventUnload);
    return () => window.removeEventListener("beforeunload", preventUnload);
  }, [leavingBlocked]);
  const exitWorkspace = async (destination?: string) => {
    if (leavingBlocked || exiting) {
      workspaceState.setMessage(
        "実行中のため、先に中断して終端状態を確認してください",
      );
      return;
    }
    setExiting(true);
    try {
      const exited = await workspaceState.exit();
      if (exited && destination) navigate(destination);
    } finally {
      setExiting(false);
    }
  };
  const leave = (destination: string) => {
    if (workspaceState.workspace?.mode === "test")
      void exitWorkspace(destination);
    else navigate(destination);
  };
  const selected = workspaceState.selected;
  return (
    <main className="min-h-screen px-3 py-4 sm:px-5 sm:py-[18px]">
      <div className="mx-auto max-w-[1420px]">
        <AppWorkspaceHeader
          activeProfile={activeProfile}
          disabled={exiting || leavingBlocked}
          onLeave={leave}
          title="検証ワークスペース"
        />
        {workspaceState.loadState === "loading" ? (
          <section
            aria-busy="true"
            className="rounded-lg border bg-card p-6 text-sm text-muted-foreground"
            role="status"
          >
            ワークスペースを読み込んでいます…
          </section>
        ) : null}
        {workspaceState.loadState === "error" ? (
          <Alert className="mb-4" variant="destructive">
            <AlertTitle>ワークスペースを読み込めませんでした</AlertTitle>
            <AlertDescription>
              <p>
                {workspaceState.loadError ??
                  "接続先を確認して、再試行してください。"}
              </p>
              <Button
                className="mt-3"
                onClick={() => void workspaceState.reload()}
                type="button"
                variant="outline"
              >
                再試行
              </Button>
            </AlertDescription>
          </Alert>
        ) : null}
        {workspaceState.message ? (
          <Alert className="mb-4" variant="destructive">
            <AlertTitle>操作を完了できませんでした</AlertTitle>
            <AlertDescription>{workspaceState.message}</AlertDescription>
          </Alert>
        ) : null}
        {workspaceState.loadState === "success" ? (
          <WorkspaceModeBar
            disabled={
              exiting || leavingBlocked || workspaceState.monitor.canceling
            }
            exiting={exiting}
            mode={workspaceState.workspace?.mode}
            onExit={() => void exitWorkspace()}
            workspaceName={workspaceState.workspace?.workspaceName}
          />
        ) : null}
        {workspaceState.loadState === "success" ? (
          <div className="grid gap-4 min-[1100px]:grid-cols-[250px_minmax(440px,1fr)_400px]">
            <ScenarioLibrary
              onCreate={workspaceState.create}
              onSelect={workspaceState.setSelectedId}
              scenarios={workspaceState.scenarios}
              selectedId={workspaceState.selectedId}
            />
            <ScenarioWorkbench
              historyVersion={workspaceState.historyVersion}
              mode={workspaceState.workspace?.mode}
              onDelete={() => {
                if (selected && window.confirm("このシナリオを削除しますか？"))
                  void workspaceState.remove(selected.id);
              }}
              onDraftChanged={workspaceState.setDraft}
              onDuplicate={() => {
                if (selected) void workspaceState.duplicate(selected.id);
              }}
              onEnter={() => {
                if (selected) void workspaceState.enter(selected.id);
              }}
              onOpenRun={(id) => void workspaceState.refreshFinalRun(id)}
              onPreview={workspaceState.previewDraft}
              onSaved={(id) => {
                workspaceState.setSelectedId(id);
                void workspaceState.reload();
              }}
              preview={workspaceState.preview}
              scenario={selected}
            />
            <WorkspaceActivityPanel
              canceling={workspaceState.monitor.canceling}
              onCancel={() => {
                if (workspaceState.run)
                  void workspaceState.monitor.cancel(workspaceState.run.runId);
              }}
              onExecute={() => void workspaceState.executeSQL()}
              onExplain={() => void workspaceState.explainSQL()}
              onSQLChange={workspaceState.setSQL}
              onStart={() => {
                if (workspaceState.selectedId)
                  void workspaceState.monitor.start(workspaceState.selectedId);
              }}
              plan={workspaceState.plan}
              run={workspaceState.run}
              runResult={workspaceState.runResult}
              sql={workspaceState.sql}
              sqlResult={workspaceState.sqlResult}
              starting={workspaceState.monitor.starting}
            />
          </div>
        ) : null}
      </div>
    </main>
  );
}
