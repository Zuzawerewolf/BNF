import type { LeetifyProfile } from "@/lib/leetify";

// Nota do Grupo: métrica PRÓPRIA do BNF, não é do Leetify.
// A tela "Como a nota é calculada" lê este arquivo, então o texto nunca fica desatualizado.

export type ScoreComponent = {
  id: string;
  label: string;
  /** Campo original na resposta do Leetify (exibido na explicação). */
  field: string;
  /** Peso em fração; a soma de todos é 1. */
  weight: number;
  better: "higher" | "lower";
  get: (p: LeetifyProfile) => number | null;
};

export const SCORE_NAME = "Nota do Grupo";
export const LOW_DATA_MATCHES = 10;

export const SCORE_COMPONENTS: ScoreComponent[] = [
  {
    id: "leetify",
    label: "Leetify Rating",
    field: "ranks.leetify",
    weight: 0.25,
    better: "higher",
    get: (p) => p.ranks.leetify,
  },
  {
    id: "aim",
    label: "Aim",
    field: "rating.aim",
    weight: 0.15,
    better: "higher",
    get: (p) => p.rating.aim,
  },
  {
    id: "positioning",
    label: "Positioning",
    field: "rating.positioning",
    weight: 0.15,
    better: "higher",
    get: (p) => p.rating.positioning,
  },
  {
    id: "utility",
    label: "Utility",
    field: "rating.utility",
    weight: 0.1,
    better: "higher",
    get: (p) => p.rating.utility,
  },
  {
    id: "clutch",
    label: "Clutch",
    field: "rating.clutch",
    weight: 0.1,
    better: "higher",
    get: (p) => p.rating.clutch,
  },
  {
    id: "opening",
    label: "Opening",
    field: "rating.opening",
    weight: 0.1,
    better: "higher",
    get: (p) => p.rating.opening,
  },
  {
    id: "trades",
    label: "Trade kills",
    field: "stats.trade_kills_success_percentage",
    weight: 0.05,
    better: "higher",
    get: (p) => p.stats.trade_kills_success_percentage,
  },
  {
    id: "winrate",
    label: "Winrate",
    field: "winrate",
    weight: 0.1,
    better: "higher",
    get: (p) => p.winrate,
  },
];
