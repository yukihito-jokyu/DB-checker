import type { Meta, StoryObj } from "@storybook/react-vite";
import { wails } from "@wails/go/models";
import { expect, within } from "storybook/test";

import { RunResult } from "./RunResults";

const meta = {
  title: "Features/Workspace/RunResult",
  component: RunResult,
} satisfies Meta<typeof RunResult>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Succeeded: Story = {
  args: {
    result: new wails.VerificationRunResponse({
      runId: "run-1",
      scenarioId: "scenario-1",
      state: "succeeded",
      phaseCounts: [{ phase: "seed", completed: 2, total: 2 }],
      measurements: [{ name: "seed", elapsedMilliseconds: 20 }],
      observations: [{ message: "差分なし" }],
      planSummaries: [{ operation: "SELECT", nodeType: "Index Scan" }],
    }),
  },
  play: async ({ canvasElement }) => {
    await expect(
      within(canvasElement).getByText("実行結果: succeeded"),
    ).toBeInTheDocument();
  },
};
