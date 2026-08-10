import type { Meta, StoryObj } from "@storybook/react-vite";
import { wails } from "@wails/go/models";
import { expect, fn, mocked, userEvent, within } from "storybook/test";

import { workspaceService } from "@/features/workspace/services/workspace";
import { ScenarioWorkbench } from "./ScenarioWorkbench";

const scenario = {
  id: "scenario-1",
  name: "注文作成",
  primaryTable: "orders",
  updatedAt: "2026-08-10T18:00:00+09:00",
};

const meta = {
  title: "Features/Workspace/ScenarioWorkbench",
  component: ScenarioWorkbench,
  args: {
    historyVersion: 0,
    mode: "normal",
    onDelete: fn(),
    onDraftChanged: fn(),
    onDuplicate: fn(),
    onEnter: fn(),
    onOpenRun: fn(),
    onPreview: fn(),
    onSaved: fn(),
    scenario,
  },
  beforeEach: () => {
    mocked(workspaceService.getScenario).mockResolvedValue(
      new wails.VerificationScenarioResponse({
        ...scenario,
        definition: {},
      }),
    );
    mocked(workspaceService.listRuns).mockResolvedValue([]);
  },
} satisfies Meta<typeof ScenarioWorkbench>;

export default meta;
type Story = StoryObj<typeof meta>;

export const TabNavigation: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const settings = canvas.getByRole("tab", { name: "シナリオ設定" });
    await userEvent.click(settings);
    await userEvent.keyboard("{ArrowRight}");

    await expect(canvas.getByRole("tab", { name: "実行履歴" })).toHaveFocus();
    await expect(canvas.getByRole("tabpanel")).toHaveTextContent(
      "実行履歴はありません。",
    );
    await userEvent.keyboard("{End}");
    await expect(
      canvas.getByRole("tab", { name: "データモード" }),
    ).toHaveFocus();
    await expect(canvas.getByRole("tabpanel")).toHaveTextContent("通常データ");
  },
};
