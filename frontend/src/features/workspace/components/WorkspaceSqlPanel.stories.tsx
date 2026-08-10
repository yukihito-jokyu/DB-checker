import type { Meta, StoryObj } from "@storybook/react-vite";
import { wails } from "@wails/go/models";
import { expect, fn, userEvent, within } from "storybook/test";

import { WorkspaceSqlPanel } from "./WorkspaceSqlPanel";

const meta = {
  title: "Features/Workspace/WorkspaceSqlPanel",
  component: WorkspaceSqlPanel,
  args: {
    onExecute: fn(),
    onExplain: fn(),
    onSQLChange: fn(),
    sql: "SELECT * FROM orders",
  },
} satisfies Meta<typeof WorkspaceSqlPanel>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  play: async ({ canvasElement, args }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "実行" }));
    await expect(args.onExecute).toHaveBeenCalled();
  },
};

export const ExecutionResult: Story = {
  args: {
    sqlResult: new wails.SQLExecutionResponse({
      columns: ["id", "name"],
      rows: [["1", "注文"]],
      affectedRows: 0,
      elapsedMilliseconds: 12,
      truncated: false,
    }),
  },
  play: async ({ canvasElement }) => {
    await expect(
      within(canvasElement).getByLabelText("SQL 実行結果"),
    ).toHaveTextContent("注文");
  },
};

export const ExecutionPlan: Story = {
  args: {
    plan: new wails.ExecutionPlanResponse({ nodes: [], rawPlan: "Index Scan" }),
  },
  play: async ({ canvasElement }) => {
    await expect(
      within(canvasElement).getByLabelText("実行計画"),
    ).toHaveTextContent("Index Scan");
  },
};
