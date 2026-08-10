import type { Meta, StoryObj } from "@storybook/react-vite";
import { wails } from "@wails/go/models";
import { expect, fn, userEvent, within } from "storybook/test";

import { WorkspaceActivityPanel } from "./WorkspaceActivityPanel";

const meta = {
  title: "Features/Workspace/WorkspaceActivityPanel",
  component: WorkspaceActivityPanel,
  args: {
    canceling: false,
    onCancel: fn(),
    onExecute: fn(),
    onExplain: fn(),
    onSQLChange: fn(),
    onStart: fn(),
    plan: new wails.ExecutionPlanResponse({
      nodes: [],
      rawPlan: "Index Scan using orders_pkey",
    }),
    runResult: new wails.VerificationRunResponse({
      runId: "run-1",
      scenarioId: "scenario-1",
      state: "succeeded",
      phaseCounts: [],
      measurements: [],
      observations: [],
      planSummaries: [],
    }),
    sql: "SELECT * FROM orders",
    sqlResult: new wails.SQLExecutionResponse({
      columns: ["id"],
      rows: [["1"]],
      affectedRows: 0,
      elapsedMilliseconds: 12,
      truncated: false,
    }),
    starting: false,
  },
} satisfies Meta<typeof WorkspaceActivityPanel>;

export default meta;
type Story = StoryObj<typeof meta>;

export const TabNavigation: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const run = canvas.getByRole("tab", { name: "負荷検証" });
    await userEvent.click(run);
    await userEvent.keyboard("{End}");

    await expect(canvas.getByRole("tab", { name: "実行計画" })).toHaveFocus();
    await expect(canvas.getByRole("tabpanel")).toHaveTextContent(
      "Index Scan using orders_pkey",
    );
    await userEvent.keyboard("{Home}");
    await expect(canvas.getByRole("tab", { name: "負荷検証" })).toHaveFocus();
    await expect(canvas.getByRole("tabpanel")).toHaveTextContent(
      "実行結果: succeeded",
    );
  },
};

export const EmptyPlan: Story = {
  args: { plan: undefined },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("tab", { name: "実行計画" }));
    await expect(
      canvas.getByRole("heading", { name: "実行計画はありません" }),
    ).toBeInTheDocument();
    await expect(
      canvas.queryByRole("button", { name: "EXPLAIN" }),
    ).not.toBeInTheDocument();
  },
};
