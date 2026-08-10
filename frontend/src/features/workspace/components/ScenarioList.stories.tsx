import type { Meta, StoryObj } from "@storybook/react-vite";
import type { ComponentProps } from "react";
import { expect, fn, within } from "storybook/test";

import { ScenarioList } from "./ScenarioList";

const scenarios = [
  {
    id: "scenario-1",
    name: "注文作成",
    primaryTable: "orders",
    updatedAt: "2026-08-10T18:00:00+09:00",
  },
  {
    id: "scenario-2",
    name: "長い名前の検証シナリオ",
    primaryTable: "order_line_items",
    updatedAt: "2026-08-10T18:01:00+09:00",
  },
] satisfies ComponentProps<typeof ScenarioList>["scenarios"];

const meta = {
  title: "Features/Workspace/ScenarioList",
  component: ScenarioList,
  args: { onCreate: fn(), onSelect: fn(), scenarios },
} satisfies Meta<typeof ScenarioList>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  args: { selectedId: "scenario-1" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByRole("list")).toBeInTheDocument();
    await expect(
      canvas.getByRole("button", { name: /注文作成/ }),
    ).toHaveAttribute("aria-current", "true");
  },
};

export const Empty: Story = {
  args: { scenarios: [] },
  play: async ({ canvasElement }) => {
    await expect(
      within(canvasElement).getByText("シナリオがありません。"),
    ).toBeInTheDocument();
  },
};
