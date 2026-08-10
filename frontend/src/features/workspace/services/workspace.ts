import { wails } from "@wails/go/models";
import {
  CancelVerificationRun,
  CompareVerificationRuns,
  CreateVerificationScenario,
  DeleteVerificationScenario,
  DuplicateVerificationScenario,
  EnterVerificationWorkspace,
  ExecuteWorkspaceSQL,
  ExitVerificationWorkspace,
  ExplainWorkspaceSQL,
  GetVerificationRun,
  GetVerificationScenario,
  GetVerificationWorkspace,
  ListVerificationRuns,
  ListVerificationScenarios,
  PreviewVerificationRun,
  StartVerificationRun,
  UpdateVerificationScenario,
} from "@wails/go/wails/AppHandler";

import { type AppResponse, unwrapResponse } from "@/lib/appResponse";

async function unwrap<T>(response: Promise<AppResponse<T>>): Promise<T> {
  return unwrapResponse(await response);
}

export type ScenarioDefinition = Record<string, unknown>;

export type CreateScenarioInput = {
  name: string;
  primaryTable: string;
  definition: ScenarioDefinition;
};

export type UpdateScenarioInput = CreateScenarioInput & { scenarioId: string };

export type PreviewRunInput = {
  scenarioId: string;
  draft?: CreateScenarioInput;
};

/** ワークスペースで使用する Wails 操作を公開する。 */
export const workspaceService = {
  getWorkspace: () => unwrap(GetVerificationWorkspace()),
  listScenarios: () => unwrap(ListVerificationScenarios()),
  getScenario: (id: string) => unwrap(GetVerificationScenario(id)),
  createScenario: (draft: CreateScenarioInput) =>
    unwrap(
      CreateVerificationScenario(
        new wails.CreateVerificationScenarioRequest(draft),
      ),
    ),
  updateScenario: (draft: UpdateScenarioInput) =>
    unwrap(
      UpdateVerificationScenario(
        new wails.UpdateVerificationScenarioRequest(draft),
      ),
    ),
  duplicateScenario: (id: string) => unwrap(DuplicateVerificationScenario(id)),
  deleteScenario: (scenarioId: string, removeWorkspace: boolean) =>
    unwrap(
      DeleteVerificationScenario(
        new wails.DeleteVerificationScenarioRequest({
          scenarioId,
          removeWorkspace,
        }),
      ),
    ),
  enter: (id: string) => unwrap(EnterVerificationWorkspace(id)),
  exit: () => unwrap(ExitVerificationWorkspace()),
  preview: (request: PreviewRunInput) =>
    unwrap(
      PreviewVerificationRun(new wails.PreviewVerificationRunRequest(request)),
    ),
  start: (id: string) => unwrap(StartVerificationRun(id)),
  cancel: (id: string) => unwrap(CancelVerificationRun(id)),
  getRun: (id: string) => unwrap(GetVerificationRun(id)),
  listRuns: (id: string) => unwrap(ListVerificationRuns(id)),
  compareRuns: (baseRunId: string, comparisonRunId: string) =>
    unwrap(
      CompareVerificationRuns(
        new wails.CompareVerificationRunsRequest({
          baseRunId,
          comparisonRunId,
        }),
      ),
    ),
  executeSQL: (sql: string) =>
    unwrap(ExecuteWorkspaceSQL(new wails.ExecuteWorkspaceSQLRequest({ sql }))),
  explainSQL: (sql: string) =>
    unwrap(ExplainWorkspaceSQL(new wails.ExecuteWorkspaceSQLRequest({ sql }))),
};
