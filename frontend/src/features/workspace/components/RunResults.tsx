import type { wails } from "@wails/go/models";

export function PreviewResult({
  preview,
}: {
  preview: wails.VerificationRunPreviewResponse;
}) {
  return (
    <section className="mt-4 rounded border p-3 text-sm">
      <h3 className="font-semibold">
        投入プレビュー {preview.ready ? "準備完了" : "確認が必要"}
      </h3>
      <p>
        投入順:{" "}
        {preview.insertOrder
          .map((table) => `${table.name} (${table.rowCount}件)`)
          .join(" → ")}
      </p>
      <p>
        削除順: {preview.deleteOrder.map((table) => table.name).join(" → ")}
      </p>
      {preview.warnings.map((warning) => (
        <p className="text-destructive" key={warning}>
          {warning}
        </p>
      ))}
    </section>
  );
}

export function RunResult({
  result,
}: {
  result: wails.VerificationRunResponse;
}) {
  return (
    <section className="mt-4 rounded border p-3 text-sm">
      <h3 className="font-semibold">実行結果: {result.state}</h3>
      <p>
        段階:{" "}
        {result.phaseCounts
          .map((phase) => `${phase.phase} ${phase.completed}/${phase.total}`)
          .join("、")}
      </p>
      <p>
        計測:{" "}
        {result.measurements
          .map(
            (measurement) =>
              `${measurement.name} ${measurement.elapsedMilliseconds}ms`,
          )
          .join("、") || "なし"}
      </p>
      <p>
        観測:{" "}
        {result.observations
          .map((observation) => observation.message)
          .join("、") || "なし"}
      </p>
      <p>
        計画:{" "}
        {result.planSummaries
          .map((plan) => `${plan.operation}: ${plan.nodeType}`)
          .join("、") || "なし"}
      </p>
    </section>
  );
}
