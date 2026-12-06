import {
  LOW_DATA_MATCHES,
  SCORE_COMPONENTS,
  type ScoreComponent,
} from "@/config/score";
import type { LeetifyProfile } from "./leetify";

export type ComponentScore = {
  id: string;
  /** Valor original do Leetify, sem alteração. */
  raw: number | null;
  /** 0–100 relativo ao grupo; null se o componente estiver ausente. */
  normalized: number | null;
  /** Peso efetivo depois de redistribuir os ausentes (soma 1). */
  effectiveWeight: number;
  /** Pontos que este componente soma na nota (as contribuições somam a nota). */
  contribution: number;
};

export type PlayerScore = {
  score: number | null;
  lowData: boolean;
  components: ComponentScore[];
};

const isNum = (v: number | null): v is number =>
  typeof v === "number" && Number.isFinite(v);

/** Seção 6.2: min–max dentro do grupo, peso redistribuído entre os presentes. */
export function computeGroupScores(
  profiles: Map<string, LeetifyProfile>,
  components: ScoreComponent[] = SCORE_COMPONENTS,
): Map<string, PlayerScore> {
  const ranges = components.map((c) => {
    const values = [...profiles.values()].map(c.get).filter(isNum);
    return { min: Math.min(...values), max: Math.max(...values) };
  });

  const out = new Map<string, PlayerScore>();
  for (const [id, profile] of profiles) {
    const parts = components.map((c, i) => {
      const raw = c.get(profile);
      if (!isNum(raw)) return { c, raw: null, normalized: null };
      const { min, max } = ranges[i];
      let n = max === min ? 50 : ((raw - min) / (max - min)) * 100;
      if (c.better === "lower") n = 100 - n;
      return { c, raw, normalized: n };
    });
    const present = parts.filter((p) => p.normalized !== null);
    const totalWeight = present.reduce((s, p) => s + p.c.weight, 0);
    const componentsOut: ComponentScore[] = parts.map((p) => {
      const w = p.normalized === null ? 0 : p.c.weight / totalWeight;
      return {
        id: p.c.id,
        raw: p.raw,
        normalized: p.normalized,
        effectiveWeight: w,
        contribution: (p.normalized ?? 0) * w,
      };
    });
    const sum = componentsOut.reduce((s, p) => s + p.contribution, 0);
    out.set(id, {
      score: totalWeight > 0 ? Math.round(sum * 10) / 10 : null,
      lowData: profile.total_matches < LOW_DATA_MATCHES,
      components: componentsOut,
    });
  }
  return out;
}
