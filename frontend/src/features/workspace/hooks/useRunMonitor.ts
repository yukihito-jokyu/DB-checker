import type { wails } from "@wails/go/models";
import { useCallback, useEffect, useRef, useState } from "react";

import { workspaceService } from "@/features/workspace/services/workspace";
import {
  type WailsEventAdapter,
  type WailsEventUnsubscribe,
  wailsEventAdapter,
} from "@/lib/wails/events";

import {
  isTerminalRunState,
  type RunState,
  type VerificationEvent,
} from "../types";

type EventKind = "started" | "progress" | "completed" | "failed" | "canceled";

type PendingEvent = {
  kind: EventKind;
  payload: VerificationEvent;
};

export type RunMonitorService = Pick<
  typeof workspaceService,
  "cancel" | "getRun" | "start"
>;

export function useRunMonitor({
  onRun,
  onFinal,
  onMessage,
  eventAdapter = wailsEventAdapter,
  service = workspaceService,
}: {
  onRun: (run: RunState) => void;
  onFinal: (result: wails.VerificationRunResponse) => void;
  onMessage: (message: string) => void;
  eventAdapter?: WailsEventAdapter;
  service?: RunMonitorService;
}) {
  const subscriptions = useRef<WailsEventUnsubscribe[]>([]);
  const activeRunId = useRef<string>();
  const pendingEvents = useRef<PendingEvent[]>([]);
  const startInFlight = useRef(false);
  const cancelInFlight = useRef(false);
  const [starting, setStarting] = useState(false);
  const [canceling, setCanceling] = useState(false);
  const cleanup = useCallback(() => {
    subscriptions.current.forEach((unsubscribe) => {
      unsubscribe();
    });
    subscriptions.current = [];
    activeRunId.current = undefined;
    pendingEvents.current = [];
  }, []);
  const finalise = useCallback(
    async (runId: string) => {
      cleanup();
      try {
        const result = await service.getRun(runId);
        onRun({ runId, state: result.state });
        onFinal(result);
      } catch {
        onMessage("実行結果を取得できませんでした");
      }
    },
    [cleanup, onFinal, onMessage, onRun, service.getRun],
  );
  const subscribe = useCallback(
    (starting: boolean) => {
      cleanup();
      const receive = (kind: EventKind, payload: VerificationEvent) => {
        if (starting && !activeRunId.current) {
          const candidateRunId = pendingEvents.current[0]?.payload.runId;
          if (kind === "started" && !candidateRunId) {
            pendingEvents.current.push({ kind, payload });
          } else if (candidateRunId === payload.runId) {
            pendingEvents.current.push({ kind, payload });
          }
          return;
        }
        if (payload.runId !== activeRunId.current) return;
        if (kind === "completed" || kind === "failed" || kind === "canceled") {
          void finalise(payload.runId);
          return;
        }
        onRun({ runId: payload.runId, state: kind, progress: payload });
      };
      (
        ["started", "progress", "completed", "failed", "canceled"] as const
      ).forEach((kind) => {
        subscriptions.current.push(
          eventAdapter.subscribe(
            `verification:run:${kind}`,
            (payload: VerificationEvent) => receive(kind, payload),
          ),
        );
      });
    },
    [cleanup, eventAdapter, finalise, onRun],
  );
  const start = useCallback(
    async (scenarioId: string) => {
      if (startInFlight.current) return;
      startInFlight.current = true;
      setStarting(true);
      subscribe(true);
      try {
        const response = await service.start(scenarioId);
        activeRunId.current = response.runId;
        onRun({ runId: response.runId, state: "starting" });
        const events = pendingEvents.current;
        pendingEvents.current = [];
        events
          .filter(({ payload }) => payload.runId === response.runId)
          .some(({ kind, payload }) => {
            if (
              kind === "completed" ||
              kind === "failed" ||
              kind === "canceled"
            ) {
              void finalise(payload.runId);
              return true;
            }
            onRun({ runId: payload.runId, state: kind, progress: payload });
            return false;
          });
      } catch {
        cleanup();
        onMessage("負荷検証を開始できませんでした");
      } finally {
        startInFlight.current = false;
        setStarting(false);
      }
    },
    [cleanup, finalise, onMessage, onRun, service, subscribe],
  );
  const resume = useCallback(
    (runId: string, state: string) => {
      if (!isTerminalRunState(state)) {
        activeRunId.current = runId;
        subscribe(false);
        activeRunId.current = runId;
        onRun({ runId, state });
      }
    },
    [onRun, subscribe],
  );
  useEffect(() => cleanup, [cleanup]);
  const cancel = useCallback(
    async (runId: string) => {
      if (cancelInFlight.current) return;
      cancelInFlight.current = true;
      setCanceling(true);
      try {
        await service.cancel(runId);
      } catch {
        onMessage("中断を要求できませんでした");
      } finally {
        cancelInFlight.current = false;
        setCanceling(false);
      }
    },
    [onMessage, service],
  );
  const leavingBlocked =
    starting || Boolean(activeRunId.current) || startInFlight.current;
  return {
    cancel,
    canceling,
    cleanup,
    leavingBlocked,
    resume,
    start,
    starting,
  };
}
