import type { wails } from "@wails/go/models";
import { Link } from "react-router-dom";

import { Button } from "@/components/ui/button";

type ProfileContext = Pick<
  wails.ActiveProfileResponse,
  "database" | "dbType" | "name" | "schema"
>;

export function AppWorkspaceHeader({
  activeProfile,
  disabled = false,
  onLeave,
  title,
}: {
  activeProfile?: ProfileContext;
  disabled?: boolean;
  onLeave?: (destination: string) => void;
  title: string;
}) {
  const workspaceActive = title === "検証ワークスペース";
  const navigate = (destination: string) => {
    if (onLeave) onLeave(destination);
  };

  return (
    <header className="mb-4 flex flex-wrap items-baseline justify-between gap-x-6 gap-y-3 border-b border-border pb-3">
      <div className="flex min-w-0 items-baseline gap-3">
        <h1 className="shrink-0 text-xl font-bold tracking-tight">
          DB Checker
        </h1>
        {activeProfile ? (
          <p className="truncate text-xs text-muted-foreground">
            {activeProfile.name} · {activeProfile.dbType} ·{" "}
            {activeProfile.database}
            {activeProfile.schema ? ` / ${activeProfile.schema}` : ""}
          </p>
        ) : null}
      </div>
      <nav
        className="flex flex-wrap items-center gap-1 text-sm"
        aria-label="画面移動"
      >
        {workspaceActive ? (
          <Button
            className="h-8 rounded-none border-b-3 border-transparent px-2 shadow-none hover:border-primary hover:bg-transparent"
            disabled={disabled}
            variant="ghost"
            onClick={() => navigate("/schema")}
          >
            スキーマ閲覧
          </Button>
        ) : (
          <span
            aria-current="page"
            className="inline-flex h-8 items-center border-b-3 border-primary px-2 text-sm font-medium text-primary"
          >
            スキーマ閲覧
          </span>
        )}
        {workspaceActive ? (
          <span
            aria-current="page"
            className="inline-flex h-8 items-center border-b-3 border-primary px-2 text-sm font-medium text-primary"
          >
            検証ワークスペース
          </span>
        ) : (
          <Button
            asChild
            className="h-8 rounded-none border-b-3 border-transparent px-2 shadow-none hover:border-primary hover:bg-transparent"
            variant="ghost"
          >
            <Link to="/workspace">検証ワークスペース</Link>
          </Button>
        )}
        {onLeave ? (
          <Button
            className="h-8 px-2 text-muted-foreground shadow-none"
            disabled={disabled}
            variant="ghost"
            onClick={() => navigate("/")}
          >
            接続先へ戻る
          </Button>
        ) : (
          <Button
            asChild
            className="h-8 px-2 text-muted-foreground shadow-none"
            variant="ghost"
          >
            <Link to="/">接続先へ戻る</Link>
          </Button>
        )}
      </nav>
    </header>
  );
}
