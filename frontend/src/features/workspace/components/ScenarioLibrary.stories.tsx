import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, userEvent, within } from "storybook/test";

import { ScenarioLibrary } from "./ScenarioLibrary";

const meta = {
  title: "Features/Workspace/ScenarioLibrary",
  component: ScenarioLibrary,
  args: {
    onCreate: fn(async () => ({ ok: true })),
    onSelect: fn(),
    scenarios: [
      {
        id: "scenario-1",
        name: "注文作成",
        primaryTable: "orders",
        updatedAt: "2026-08-10T18:00:00+09:00",
      },
    ],
  },
} satisfies Meta<typeof ScenarioLibrary>;

export default meta;
type Story = StoryObj<typeof meta>;
const validDefinition =
  '{"childTables":[],"rowCounts":{"products":1},"columnGenerators":{"products":{"id":{"kind":"uuid"}}},"sql":["SELECT * FROM products"],"warmupRuns":0,"iterations":1,"timeLimitSeconds":1}';

export const CreateDialog: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "新規シナリオ" }));
    const dialog = within(canvasElement.ownerDocument.body);
    await expect(dialog.getByRole("dialog")).toBeInTheDocument();
    await userEvent.type(dialog.getByLabelText("シナリオ名"), "在庫確認");
    await userEvent.type(dialog.getByLabelText("主対象テーブル"), "products");
    await userEvent.click(dialog.getByLabelText("シナリオ定義（JSON）"));
    await userEvent.paste(validDefinition);
    await expect(
      dialog.getByRole("button", { name: "作成する" }),
    ).toBeEnabled();
  },
};

export const SelectedCard: Story = {
  args: { selectedId: "scenario-1" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText("主対象: orders")).toBeInTheDocument();
    await expect(canvas.getByText(/更新: 2026-08-10/)).toBeInTheDocument();
  },
};

export const InvalidDefinition: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "新規シナリオ" }));
    const dialog = within(canvasElement.ownerDocument.body);
    await userEvent.click(dialog.getByLabelText("シナリオ定義（JSON）"));
    await userEvent.paste("{");

    await expect(
      dialog.getByText("シナリオ定義は JSON 形式で入力してください"),
    ).toBeInTheDocument();
    await expect(
      dialog.getByRole("button", { name: "作成する" }),
    ).toBeDisabled();
  },
};

export const BackendValidationFailure: Story = {
  args: {
    onCreate: fn(async () => ({
      ok: false,
      message: "主対象テーブルの生成規則を確認してください",
    })),
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "新規シナリオ" }));
    const dialog = within(canvasElement.ownerDocument.body);
    await userEvent.type(dialog.getByLabelText("シナリオ名"), "在庫確認");
    await userEvent.type(dialog.getByLabelText("主対象テーブル"), "products");
    await userEvent.click(dialog.getByLabelText("シナリオ定義（JSON）"));
    await userEvent.paste(validDefinition);
    await userEvent.click(dialog.getByRole("button", { name: "作成する" }));

    await expect(
      dialog.getByText("主対象テーブルの生成規則を確認してください"),
    ).toBeInTheDocument();
  },
};
