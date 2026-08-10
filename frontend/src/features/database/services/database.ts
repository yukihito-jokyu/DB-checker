import { wails } from "@wails/go/models";
import {
  DeleteTableRow,
  GetDatabaseSchema,
  GetTableStatistics,
  GetTableStructure,
  InsertTableRow,
  ListTableRows,
  LoadFlowState,
  SaveFlowState,
  UpdateTableCell,
} from "@wails/go/wails/AppHandler";

import { type AppResponse, unwrapResponse } from "@/lib/appResponse";

async function unwrap<T>(response: Promise<AppResponse<T>>): Promise<T> {
  return unwrapResponse(await response);
}

/** データベースのスキーマを取得する。 */
export async function getDatabaseSchema(): Promise<wails.DatabaseSchemaResponse> {
  return unwrapResponse(await GetDatabaseSchema());
}

/** テーブル詳細を並行して取得する。 */
export async function getTableDetails(table: string) {
  const [structure, statistics, rows] = await Promise.allSettled([
    unwrap(GetTableStructure(table)),
    unwrap(GetTableStatistics(table)),
    unwrap(ListTableRows(new wails.ListTableRowsRequest({ table, page: 1 }))),
  ]);
  return { structure, statistics, rows };
}

/** テーブル構造を取得する。 */
export function getTableStructure(table: string) {
  return unwrap(GetTableStructure(table));
}

/** テーブル統計を取得する。 */
export function getTableStatistics(table: string) {
  return unwrap(GetTableStatistics(table));
}

/** テーブル行を条件付きで取得する。 */
export function listTableRows(request: object) {
  return unwrap(ListTableRows(new wails.ListTableRowsRequest(request)));
}

/** テーブルへ行を追加する。 */
export function insertTableRow(request: object) {
  return unwrap(InsertTableRow(new wails.InsertTableRowRequest(request)));
}

/** テーブルのセルを更新する。 */
export function updateTableCell(request: object) {
  return unwrap(UpdateTableCell(new wails.UpdateTableCellRequest(request)));
}

/** テーブルから行を削除する。 */
export function deleteTableRow(request: object) {
  return unwrap(DeleteTableRow(new wails.DeleteTableRowRequest(request)));
}

/** 保存済みのフロー状態を取得する。 */
export async function loadFlowState(): Promise<wails.FlowStateResponse> {
  return unwrap(LoadFlowState());
}

/** 確定したフロー状態を保存する。 */
export async function saveFlowState(
  tableStates: Record<string, wails.TableFlowStateRequest>,
): Promise<wails.FlowStateResponse> {
  return unwrap(
    SaveFlowState(new wails.SaveFlowStateRequest({ version: 1, tableStates })),
  );
}
