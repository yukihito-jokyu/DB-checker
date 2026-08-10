import type { Meta, StoryObj } from "@storybook/react-vite";
import { wails } from "@wails/go/models";
import { useMemo, useRef, useState } from "react";
import { expect, userEvent, waitFor, within } from "storybook/test";

import type { WailsEventAdapter } from "@/lib/wails/events";

import type { VerificationEvent } from "../types";
import { type RunMonitorService, useRunMonitor } from "./useRunMonitor";

type Mode = "events" | "failure" | "immediateTerminal" | "repeated";

type EventBus = WailsEventAdapter & {
  emit: (eventName: string, payload: VerificationEvent) => void;
};

function createEventBus(): EventBus {
  const handlers = new Map<string, Set<(payload: VerificationEvent) => void>>();
  return {
    subscribe: (eventName, handler) => {
      const listeners = handlers.get(eventName) ?? new Set();
      listeners.add(handler as (payload: VerificationEvent) => void);
      handlers.set(eventName, listeners);
      return () =>
        listeners.delete(handler as (payload: VerificationEvent) => void);
    },
    emit: (eventName, payload) => {
      handlers.get(eventName)?.forEach((handler) => {
        handler(payload);
      });
    },
  };
}

function finalRun(runId: string): wails.VerificationRunResponse {
  return new wails.VerificationRunResponse({
    runId,
    scenarioId: "scenario-1",
    state: "succeeded",
    phaseCounts: [],
    measurements: [],
    observations: [],
    planSummaries: [],
  });
}

function RunMonitorHarness({ mode }: { mode: Mode }) {
  const events = useMemo(createEventBus, []);
  const starts = useRef(0);
  const [run, setRun] = useState("");
  const [final, setFinal] = useState("");
  const [message, setMessage] = useState("");
  const service = useMemo<RunMonitorService>(
    () => ({
      start: async () => {
        starts.current += 1;
        if (mode === "failure") throw new Error("failed");
        if (mode === "repeated") return new Promise(() => undefined);
        events.emit("verification:run:started", {
          runId: "run-1",
          scenarioId: "scenario-1",
        });
        events.emit("verification:run:progress", {
          runId: "other-run",
          scenarioId: "scenario-1",
          completed: 9,
          total: 9,
        });
        if (mode === "immediateTerminal") {
          events.emit("verification:run:progress", {
            runId: "run-1",
            scenarioId: "scenario-1",
            completed: 1,
            total: 1,
          });
          events.emit("verification:run:completed", {
            runId: "run-1",
            scenarioId: "scenario-1",
          });
        }
        return { runId: "run-1" };
      },
      cancel: async () => ({ runId: "run-1", state: "canceling" }),
      getRun: async (runId) => finalRun(runId),
    }),
    [events, mode],
  );
  const monitor = useRunMonitor({
    eventAdapter: events,
    onFinal: (value) => setFinal(value.state),
    onMessage: setMessage,
    onRun: (value) => setRun(`${value.runId}:${value.state}`),
    service,
  });
  return (
    <div>
      <button onClick={() => void monitor.start("scenario-1")} type="button">
        開始
      </button>
      <button
        disabled={mode !== "events"}
        onClick={() =>
          events.emit("verification:run:completed", {
            runId: "run-1",
            scenarioId: "scenario-1",
          })
        }
        type="button"
      >
        完了を通知
      </button>
      <output aria-label="実行状態">{run}</output>
      <output aria-label="最終状態">{final}</output>
      <output aria-label="メッセージ">{message}</output>
      <output aria-label="開始回数">{starts.current}</output>
      <output aria-label="離脱禁止">
        {monitor.leavingBlocked ? "はい" : "いいえ"}
      </output>
    </div>
  );
}

const meta = {
  title: "Features/Workspace/RunMonitor",
  component: RunMonitorHarness,
} satisfies Meta<typeof RunMonitorHarness>;

export default meta;
type Story = StoryObj<typeof meta>;

export const EventBoundary: Story = {
  args: { mode: "events" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "開始" }));
    await expect(canvas.getByLabelText("実行状態")).toHaveTextContent(
      "run-1:started",
    );
    await expect(canvas.getByLabelText("離脱禁止")).toHaveTextContent("はい");

    await userEvent.click(canvas.getByRole("button", { name: "完了を通知" }));
    await waitFor(() =>
      expect(canvas.getByLabelText("最終状態")).toHaveTextContent("succeeded"),
    );
  },
};

export const StartFailure: Story = {
  args: { mode: "failure" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "開始" }));
    await waitFor(() =>
      expect(canvas.getByLabelText("メッセージ")).toHaveTextContent(
        "負荷検証を開始できませんでした",
      ),
    );
    await expect(canvas.getByLabelText("離脱禁止")).toHaveTextContent("いいえ");
  },
};

export const ImmediateTerminalEvent: Story = {
  args: { mode: "immediateTerminal" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "開始" }));

    await waitFor(() =>
      expect(canvas.getByLabelText("最終状態")).toHaveTextContent("succeeded"),
    );
    await expect(canvas.getByLabelText("離脱禁止")).toHaveTextContent("いいえ");
  },
};

export const RepeatedStart: Story = {
  args: { mode: "repeated" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const start = canvas.getByRole("button", { name: "開始" });
    await userEvent.click(start);
    await userEvent.click(start);
    await expect(canvas.getByLabelText("開始回数")).toHaveTextContent("1");
    await expect(canvas.getByLabelText("離脱禁止")).toHaveTextContent("はい");
  },
};
