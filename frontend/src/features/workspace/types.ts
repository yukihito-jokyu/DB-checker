export type VerificationEvent = {
  runId: string;
  scenarioId: string;
  phase?: string;
  completed?: number;
  total?: number;
  succeeded?: number;
  failed?: number;
};

export type RunState = {
  runId: string;
  state: string;
  progress?: VerificationEvent;
  error?: string;
};

export const terminalRunStates = new Set([
  "completed",
  "succeeded",
  "failed",
  "canceled",
]);

export function isTerminalRunState(state?: string) {
  return Boolean(state && terminalRunStates.has(state));
}
