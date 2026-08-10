import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, within } from "storybook/test";

import { SchemaFlowCanvas } from "./SchemaFlowCanvas";

const meta = {
  title: "Features/Database/SchemaFlowCanvas",
  component: SchemaFlowCanvas,
  args: {
    edges: [],
    nodes: [
      {
        id: "orders",
        position: { x: 80, y: 100 },
        data: { label: "orders" },
      },
      {
        id: "customers",
        position: { x: 330, y: 220 },
        data: { label: "customers" },
      },
    ],
    onNodesChange: fn(),
    onReload: fn(),
    onSave: fn(),
    onSearchChange: fn(),
    onSelectTable: fn(),
    search: "",
  },
} satisfies Meta<typeof SchemaFlowCanvas>;

export default meta;
type Story = StoryObj<typeof meta>;

export const ToolbarAndCandidates: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      canvas.getByRole("textbox", { name: "テーブル名を検索" }),
    ).toBeInTheDocument();
    await expect(canvas.getByText("候補 2件")).toBeInTheDocument();
    await expect(
      canvas.getByRole("button", { name: "全体を表示" }),
    ).toBeInTheDocument();
  },
};
