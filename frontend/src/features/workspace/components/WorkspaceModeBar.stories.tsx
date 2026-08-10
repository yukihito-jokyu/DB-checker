import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, within } from "storybook/test";

import { WorkspaceModeBar } from "./WorkspaceModeBar";

const meta = {
  title: "Features/Workspace/WorkspaceModeBar",
  component: WorkspaceModeBar,
  args: {
    disabled: false,
    exiting: false,
    mode: "test",
    onExit: fn(),
    workspaceName: "orders_verification",
  },
} satisfies Meta<typeof WorkspaceModeBar>;

export default meta;
type Story = StoryObj<typeof meta>;

export const VerificationMode: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      canvas.getByText("検証データ：orders_verification"),
    ).toBeInTheDocument();
    await expect(
      canvas.getByRole("button", { name: "通常データへ戻す" }),
    ).toBeEnabled();
  },
};
