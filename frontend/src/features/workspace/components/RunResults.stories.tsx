import type { Meta, StoryObj } from "@storybook/react-vite";
import { wails } from "@wails/go/models";
import { expect, within } from "storybook/test";

import { PreviewResult } from "./RunResults";

const preview = new wails.VerificationRunPreviewResponse({
  ready: false,
  insertOrder: [{ name: "orders", rowCount: 2 }],
  deleteOrder: [{ name: "orders", rowCount: 2 }],
  warnings: ["外部キーを確認してください"],
});
const previewMeta = {
  title: "Features/Workspace/PreviewResult",
  component: PreviewResult,
} satisfies Meta<typeof PreviewResult>;

export default previewMeta;
type PreviewStory = StoryObj<typeof previewMeta>;

export const NeedsConfirmation: PreviewStory = {
  args: { preview },
  play: async ({ canvasElement }) => {
    await expect(
      within(canvasElement).getByText("外部キーを確認してください"),
    ).toBeInTheDocument();
  },
};
