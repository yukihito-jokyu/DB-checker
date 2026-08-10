import type { Meta, StoryObj } from "@storybook/react-vite";
import { wails } from "@wails/go/models";
import type { ComponentProps } from "react";
import { expect, fn, userEvent, within } from "storybook/test";

import { TableDetails } from "./TableDetails";

type Details = NonNullable<ComponentProps<typeof TableDetails>["details"]>;

const unavailable: Details = {
  structure: { status: "rejected", reason: new Error("structure") },
  statistics: { status: "rejected", reason: new Error("statistics") },
  rows: { status: "rejected", reason: new Error("rows") },
};

const loaded: Details = {
  structure: {
    status: "fulfilled",
    value: new wails.TableStructureResponse({
      table: {
        namespace: "public",
        name: "orders",
        columns: [
          {
            name: "id",
            dataType: "uuid",
            nullable: false,
            isPrimaryKey: true,
            isForeignKey: false,
            isUnique: true,
            isGenerated: false,
          },
          {
            name: "customer_id",
            dataType: "uuid",
            nullable: false,
            isPrimaryKey: false,
            isForeignKey: true,
            isUnique: false,
            isGenerated: false,
          },
        ],
      },
      foreignKeys: [
        {
          name: "orders_customer_id_fkey",
          fromTable: "orders",
          fromColumns: ["customer_id"],
          toTable: "customers",
          toColumns: ["id"],
        },
      ],
      indexes: [
        {
          name: "orders_customer_id_idx",
          columns: ["customer_id"],
          unique: false,
          kind: "btree",
        },
      ],
    }),
  },
  statistics: {
    status: "fulfilled",
    value: new wails.TableStatisticsResponse({
      table: "orders",
      rowCount: { value: 120, status: "available" },
      columnCount: 2,
      collectedAt: "2026-08-10T20:00:00+09:00",
      status: "complete",
      columns: [
        {
          name: "id",
          nullCount: { value: 0, status: "available" },
          distinctCount: { value: 120, status: "available" },
          duplicateCount: { value: 0, status: "available" },
          min: { value: "0001", status: "available" },
          max: { value: "0120", status: "available" },
        },
      ],
      foreignKeys: [],
    }),
  },
  rows: {
    status: "fulfilled",
    value: new wails.TableRowsResponse({
      rows: [],
      totalCount: 0,
      page: 1,
      pageSize: 50,
    }),
  },
};

const meta = {
  title: "Features/Database/TableDetails",
  component: TableDetails,
  args: {
    onRetryStatistics: fn(async () => undefined),
    onRetryStructure: fn(),
    table: "orders",
  },
} satisfies Meta<typeof TableDetails>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Loading: Story = {
  play: async ({ canvasElement }) => {
    await expect(within(canvasElement).getByRole("status")).toHaveTextContent(
      "テーブル詳細を読み込んでいます…",
    );
  },
};

export const PartialFailure: Story = {
  args: { details: unavailable },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      canvas.getByRole("button", { name: "構造を再試行" }),
    ).toBeEnabled();
    await userEvent.click(canvas.getByRole("tab", { name: "データ" }));
    await expect(
      canvas.getByText("データを取得できませんでした"),
    ).toBeInTheDocument();
  },
};

export const Loaded: Story = {
  args: { details: loaded },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      canvas.getByRole("heading", { name: "カラム・制約" }),
    ).toBeInTheDocument();
    await expect(
      canvas.getByText("orders_customer_id_fkey"),
    ).toBeInTheDocument();
    await userEvent.click(canvas.getByRole("tab", { name: "統計" }));
    await expect(canvas.getByText("総行数")).toBeInTheDocument();
    await expect(canvas.getAllByText("120")).toHaveLength(2);
  },
};

export const Tabs: Story = {
  args: { details: unavailable },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const structure = canvas.getByRole("tab", { name: "構造" });
    await userEvent.click(canvas.getByRole("tab", { name: "統計" }));
    await expect(canvas.getByRole("tabpanel")).toHaveTextContent(
      "統計を取得できませんでした",
    );
    await userEvent.click(structure);
    await userEvent.keyboard("{ArrowRight}");
    await expect(canvas.getByRole("tab", { name: "統計" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
  },
};
