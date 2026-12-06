import metrics from "../../data/metrics.json";

const DESCRIPTIONS: Record<string, string> = metrics;

/** Tooltip: o que a métrica significa (data/metrics.json) e o nome do campo na API. */
export function describe(field: string): string {
  const d = DESCRIPTIONS[field];
  return d
    ? `${d}

Campo: ${field}`
    : field;
}
