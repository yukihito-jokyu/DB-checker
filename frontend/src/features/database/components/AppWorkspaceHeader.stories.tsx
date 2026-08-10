import type { Meta, StoryObj } from "@storybook/react-vite";
import { MemoryRouter } from "react-router-dom";
import { expect, fn, within } from "storybook/test";

import { AppWorkspaceHeader } from "./AppWorkspaceHeader";

const meta = {
  title: "Features/Database/AppWorkspaceHeader",
  component: AppWorkspaceHeader,
  decorators: [
    (Story) => (
      <MemoryRouter>
        <Story />
      </MemoryRouter>
    ),
  ],
  args: {
    activeProfile: {
      name: "local-postgres",
      dbType: "PostgreSQL",
      database: "app",
      schema: "public",
    },
    onLeave: fn(),
    title: "検証ワークスペース",
  },
} satisfies Meta<typeof AppWorkspaceHeader>;

export default meta;
type Story = StoryObj<typeof meta>;

export const WorkspaceNavigation: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      canvas.getByRole("heading", { name: "DB Checker" }),
    ).toBeInTheDocument();
    await expect(
      canvas.getByText("local-postgres · PostgreSQL · app / public"),
    ).toBeInTheDocument();
    await expect(canvas.getByText("検証ワークスペース")).toHaveAttribute(
      "aria-current",
      "page",
    );
  },
};

export const SchemaNavigation: Story = {
  args: {
    onLeave: undefined,
    title: "スキーマ閲覧",
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText("スキーマ閲覧")).toHaveAttribute(
      "aria-current",
      "page",
    );
    await expect(
      canvas.getByRole("link", { name: "検証ワークスペース" }),
    ).toBeInTheDocument();
  },
};
