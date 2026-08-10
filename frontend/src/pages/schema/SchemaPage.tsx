import "@xyflow/react/dist/style.css";
import { Link } from "react-router-dom";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { AppWorkspaceHeader } from "@/features/database/components/AppWorkspaceHeader";
import { SchemaScreen } from "@/features/database/components/SchemaScreen";
import { useSchema } from "@/features/database/hooks/useSchema";

export function SchemaPage() {
  const schemaState = useSchema();
  return (
    <main className="min-h-screen px-3 py-4 sm:px-5 sm:py-[18px]">
      <div className="mx-auto max-w-[1420px]">
        <AppWorkspaceHeader
          activeProfile={schemaState.schema?.activeProfile}
          title="スキーマ閲覧"
        />
        {schemaState.message ? (
          <Alert className="mb-4">
            <AlertTitle>レイアウト</AlertTitle>
            <AlertDescription>{schemaState.message}</AlertDescription>
          </Alert>
        ) : null}
        {schemaState.loadState === "loading" ? (
          <p role="status">スキーマを読み込んでいます…</p>
        ) : null}
        {schemaState.loadState === "error" ? (
          <Alert variant="destructive">
            <AlertTitle>
              {schemaState.loadError?.title ?? "スキーマを取得できませんでした"}
            </AlertTitle>
            <AlertDescription>
              {schemaState.loadError?.description ??
                "接続先を確認して、再試行してください。"}
            </AlertDescription>
            <div className="mt-3 flex flex-wrap gap-2">
              <Button asChild variant="outline">
                <Link to="/">接続先を確認</Link>
              </Button>
              <Button type="button" onClick={() => void schemaState.load()}>
                再試行
              </Button>
            </div>
          </Alert>
        ) : null}
        {schemaState.loadState === "success" &&
        schemaState.schema?.tables.length === 0 ? (
          <section className="rounded-lg border p-6">
            <h2 className="font-bold">テーブルがありません</h2>
            <Button className="mt-3" onClick={() => void schemaState.load()}>
              スキーマを再読み込み
            </Button>
          </section>
        ) : null}
        {schemaState.loadState === "success" &&
        schemaState.schema &&
        schemaState.schema.tables.length > 0 ? (
          <SchemaScreen
            details={schemaState.details}
            edges={schemaState.edges}
            nodes={schemaState.visibleNodes}
            onNodesChange={schemaState.onNodesChange}
            onReload={() => void schemaState.reloadSchema()}
            onRetryStatistics={schemaState.retryStatistics}
            onRetryStructure={schemaState.retryStructure}
            onSave={schemaState.saveNodes}
            onSearchChange={schemaState.setSearch}
            onSelectTable={schemaState.setSelectedTable}
            search={schemaState.search}
            selectedTable={schemaState.selectedTable}
          />
        ) : null}
      </div>
    </main>
  );
}
