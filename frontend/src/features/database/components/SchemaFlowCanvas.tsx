import {
  Background,
  Controls,
  type Edge,
  type Node,
  type OnNodesChange,
  ReactFlow,
  ReactFlowProvider,
  useReactFlow,
} from "@xyflow/react";

import { Button } from "@/components/ui/button";

export function SchemaFlowCanvas({
  edges,
  nodes,
  onNodesChange,
  onReload,
  onSelectTable,
  onSave,
  search,
  onSearchChange,
}: {
  edges: Edge[];
  nodes: Node[];
  onNodesChange: OnNodesChange;
  onReload: () => void;
  onSave: () => void;
  onSearchChange: (search: string) => void;
  onSelectTable: (table: string) => void;
  search: string;
}) {
  return (
    <ReactFlowProvider>
      <SchemaFlowCanvasContent
        edges={edges}
        nodes={nodes}
        onNodesChange={onNodesChange}
        onReload={onReload}
        onSave={onSave}
        onSearchChange={onSearchChange}
        onSelectTable={onSelectTable}
        search={search}
      />
    </ReactFlowProvider>
  );
}

function SchemaFlowCanvasContent({
  edges,
  nodes,
  onNodesChange,
  onReload,
  onSave,
  onSearchChange,
  onSelectTable,
  search,
}: {
  edges: Edge[];
  nodes: Node[];
  onNodesChange: OnNodesChange;
  onReload: () => void;
  onSave: () => void;
  onSearchChange: (search: string) => void;
  onSelectTable: (table: string) => void;
  search: string;
}) {
  return (
    <section className="relative h-[600px] overflow-hidden rounded-xl border bg-card shadow-sm">
      <div className="absolute left-3 top-3 z-10 flex max-w-[calc(100%-1.5rem)] flex-wrap gap-2">
        <input
          aria-label="テーブル名を検索"
          className="h-9 w-40 rounded-md border bg-background px-3 text-sm shadow-sm"
          placeholder="テーブル名を検索"
          value={search}
          onChange={(event) => onSearchChange(event.target.value)}
        />
        <span className="inline-flex h-9 items-center rounded-md border bg-background px-3 text-sm text-muted-foreground shadow-sm">
          候補 {nodes.length}件
        </span>
        <FitViewButton />
        <Button className="h-9" onClick={onReload} size="sm">
          スキーマを再読み込み
        </Button>
      </div>
      <ReactFlow
        edges={edges}
        fitView
        nodes={nodes}
        onNodeClick={(_, node) => onSelectTable(node.id)}
        onNodeDragStop={onSave}
        onNodesChange={onNodesChange}
      >
        <Background color="#d7dfec" gap={16} size={1} />
        <Controls />
      </ReactFlow>
    </section>
  );
}

function FitViewButton() {
  const { fitView } = useReactFlow();
  return (
    <Button
      className="h-9"
      onClick={() => void fitView({ duration: 250 })}
      size="sm"
      variant="outline"
    >
      全体を表示
    </Button>
  );
}
