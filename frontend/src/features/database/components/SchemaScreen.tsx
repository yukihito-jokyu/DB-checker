import type { Edge, Node, OnNodesChange } from "@xyflow/react";
import type { getTableDetails } from "../services/database";
import { SchemaDetailsPanel } from "./SchemaDetailsPanel";
import { SchemaFlowCanvas } from "./SchemaFlowCanvas";

type Details = Awaited<ReturnType<typeof getTableDetails>>;

export function SchemaScreen(props: {
  details?: Details;
  edges: Edge[];
  nodes: Node[];
  onNodesChange: OnNodesChange;
  onReload: () => void;
  onRetryStatistics: () => Promise<void>;
  onRetryStructure: () => void;
  onSave: () => void;
  onSearchChange: (search: string) => void;
  onSelectTable: (table: string) => void;
  search: string;
  selectedTable?: string;
}) {
  return (
    <div className="grid gap-4 min-[1100px]:grid-cols-[minmax(500px,1fr)_440px]">
      <SchemaFlowCanvas
        edges={props.edges}
        nodes={props.nodes}
        onNodesChange={props.onNodesChange}
        onReload={props.onReload}
        onSave={props.onSave}
        onSearchChange={props.onSearchChange}
        onSelectTable={props.onSelectTable}
        search={props.search}
      />
      <SchemaDetailsPanel
        details={props.details}
        onRetryStatistics={props.onRetryStatistics}
        onRetryStructure={props.onRetryStructure}
        table={props.selectedTable}
      />
    </div>
  );
}
