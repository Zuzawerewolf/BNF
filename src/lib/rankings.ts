import type { LeetifyProfile } from "./leetify";

export type RankPlayer = {
  id: string;
  name: string;
  profile: LeetifyProfile;
  score: number | null;
};

export type RankingDef = {
  id: string;
  title: string;
  /** Campo de origem; "nota" = Nota do Grupo (nossa). */
  field: string;
  order: "desc" | "asc";
  /** Ranking de zoeira: o último ganha o selo de "pior". */
  zoeira?: boolean;
  get: (p: RankPlayer) => number | null;
};

export type RankingEntry = { id: string; value: number | null };
export type Ranking = {
  def: Omit<RankingDef, "get">;
  entries: RankingEntry[];
};

// Seção 7. Valores exibidos exatamente como vêm do Leetify.
export const RANKINGS: RankingDef[] = [
  {
    id: "nota",
    title: "Nota do Grupo",
    field: "nota",
    order: "desc",
    get: (p) => p.score,
  },
  {
    id: "leetify",
    title: "Leetify Rating",
    field: "ranks.leetify",
    order: "desc",
    get: (p) => p.profile.ranks.leetify,
  },
  {
    id: "premier",
    title: "Premier",
    field: "ranks.premier",
    order: "desc",
    get: (p) => p.profile.ranks.premier,
  },
  {
    id: "faceit",
    title: "Faceit",
    field: "ranks.faceit_elo",
    order: "desc",
    get: (p) => p.profile.ranks.faceit_elo,
  },
  {
    id: "aim",
    title: "Aim",
    field: "rating.aim",
    order: "desc",
    get: (p) => p.profile.rating.aim,
  },
  {
    id: "positioning",
    title: "Positioning",
    field: "rating.positioning",
    order: "desc",
    get: (p) => p.profile.rating.positioning,
  },
  {
    id: "utility",
    title: "Utility",
    field: "rating.utility",
    order: "desc",
    get: (p) => p.profile.rating.utility,
  },
  {
    id: "flash_thrown",
    title: "Quem usa mais flash",
    field: "stats.flashbang_thrown",
    order: "desc",
    get: (p) => p.profile.stats.flashbang_thrown,
  },
  {
    id: "flash_hit",
    title: "Flash que funciona",
    field: "stats.flashbang_hit_foe_per_flashbang",
    order: "desc",
    get: (p) => p.profile.stats.flashbang_hit_foe_per_flashbang,
  },
  {
    id: "flash_kill",
    title: "Flash que vira kill",
    field: "stats.flashbang_leading_to_kill",
    order: "desc",
    get: (p) => p.profile.stats.flashbang_leading_to_kill,
  },
  {
    id: "flash_friend",
    title: "Cega o próprio time",
    field: "stats.flashbang_hit_friend_per_flashbang",
    order: "desc",
    zoeira: true,
    get: (p) => p.profile.stats.flashbang_hit_friend_per_flashbang,
  },
  {
    id: "reaction",
    title: "Tempo de reação",
    field: "stats.reaction_time_ms",
    order: "asc",
    get: (p) => p.profile.stats.reaction_time_ms,
  },
  {
    id: "hs",
    title: "HS",
    field: "stats.accuracy_head",
    order: "desc",
    get: (p) => p.profile.stats.accuracy_head,
  },
  {
    id: "winrate",
    title: "Winrate",
    field: "winrate",
    order: "desc",
    get: (p) => p.profile.winrate,
  },
];

const isNum = (v: number | null): v is number =>
  typeof v === "number" && Number.isFinite(v);

/** Desempate estável: ranks.leetify (maior primeiro, nulos no fim), depois nome. */
export function tieBreak(a: RankPlayer, b: RankPlayer): number {
  const la = a.profile.ranks.leetify;
  const lb = b.profile.ranks.leetify;
  if (la !== lb) {
    if (!isNum(la)) return 1;
    if (!isNum(lb)) return -1;
    return lb - la;
  }
  return a.name.localeCompare(b.name, "pt-BR");
}

/** Do melhor ao pior; valores nulos ("sem rank") sempre no fim. */
export function buildRanking(def: RankingDef, players: RankPlayer[]): Ranking {
  const sorted = players
    .map((p) => ({ p, value: def.get(p) }))
    .sort((a, b) => {
      const va = isNum(a.value) ? a.value : null;
      const vb = isNum(b.value) ? b.value : null;
      if (va === null || vb === null) {
        if (va !== vb) return va === null ? 1 : -1;
      } else if (va !== vb) {
        return def.order === "desc" ? vb - va : va - vb;
      }
      return tieBreak(a.p, b.p);
    });
  const { id, title, field, order, zoeira } = def;
  return {
    def: { id, title, field, order, zoeira },
    entries: sorted.map(({ p, value }) => ({
      id: p.id,
      value: isNum(value) ? value : null,
    })),
  };
}

export function buildRankings(players: RankPlayer[]): Ranking[] {
  return RANKINGS.map((def) => buildRanking(def, players));
}

/** Barra de 8% a 100% entre o pior e o melhor do grupo (funciona com negativos). */
export function barWidth(v: number, values: number[], order: "asc" | "desc") {
  const lo = Math.min(...values);
  const hi = Math.max(...values);
  if (hi === lo) return 100;
  const t = (v - lo) / (hi - lo);
  return 8 + (order === "desc" ? t : 1 - t) * 92;
}
