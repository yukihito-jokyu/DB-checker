import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, within } from "storybook/test";
import { RunPanel } from "./RunPanel";

const meta = {
  title: "Features/Workspace/RunPanel",
  component: RunPanel,
  args: { onStart: fn(), onCancel: fn() },
} satisfies Meta<typeof RunPanel>;
export default meta;
type Story = StoryObj<typeof meta>;
export const Succeeded: Story = {
  args: { run: { runId: "run-1", state: "succeeded" } },
  play: async ({ canvasElement }) => {
    await expect(
      within(canvasElement).getByRole("button", { name: "負荷検証を開始" }),
    ).toBeEnabled();
  },
};
export const Running: Story = {
  args: {
    run: {
      runId: "run-1",
      state: "progress",
      progress: {
        runId: "run-1",
        scenarioId: "scenario-1",
        completed: 2,
        total: 4,
      },
    },
  },
  play: async ({ canvasElement }) => {
    await expect(
      within(canvasElement).getByRole("progressbar"),
    ).toHaveAttribute("aria-valuenow", "2");
  },
};

export const Starting: Story = {
  args: { starting: true },
  play: async ({ canvasElement }) => {
    await expect(
      within(canvasElement).getByRole("button", { name: "開始中…" }),
    ).toBeDisabled();
  },
};

export const Canceling: Story = {
  args: {
    canceling: true,
    run: { runId: "run-1", state: "progress" },
  },
  play: async ({ canvasElement }) => {
    await expect(
      within(canvasElement).getByRole("button", { name: "中断を要求中…" }),
    ).toBeDisabled();
  },
};
