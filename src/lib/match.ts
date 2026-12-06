import { matchOutcome, type Outcome } from "./group";
import type { LeetifyMatch, LeetifyMatchPlayerStats } from "./leetify";

// Campos do /matches enviados ao navegador (o resto fica no servidor).
// Atenção: aqui precisão é FRAÇÃO 0–1 e reaction_time é em SEGUNDOS.
const STAT_KEYS = [
  "total_kills",
  "total_deaths",
  "total_assists",
  "kd_ratio",
  "dpr",
  "total_hs_kills",
  "mvps",
  "rounds_count",
  "leetify_rating",
  "ct_leetify_rating",
  "t_leetify_rating",
  "multi1k",
  "multi2k",
  "multi3k",
  "multi4k",
  "multi5k",
  "accuracy",
  "accuracy_enemy_spotted",
  "accuracy_head",
  "spray_accuracy",
  "flashbang_thrown",
  "flashbang_hit_foe",
  "flashbang_leading_to_kill",
  "he_thrown",
  "molotov_thrown",
  "smoke_thrown",
  "trade_kill_opportunities",
  "trade_kills_succeed",
  "traded_death_opportunities",
  "traded_deaths_succeed",
] as const;

export type MatchRow = {
  id: string;
  finished_at: string;
  map_name: string;
  data_source: string;
  has_banned_player: boolean;
  outcome: Outcome | null;
  /** [placar do time do jogador, placar do outro time] */
  score: [number, number] | null;
  stats: Pick<LeetifyMatchPlayerStats, (typeof STAT_KEYS)[number]>;
};

/** Partidas do jogador, da mais nova para a mais antiga, só com os stats do próprio ID. */
export function toMatchRows(
  matches: LeetifyMatch[],
  steam64Id: string,
  profileOutcomes: Map<string, string>,
): MatchRow[] {
  return matches
    .flatMap((m) => {
      const me = m.stats.find((s) => s.steam64_id === steam64Id);
      if (!me) return [];
      const mine = m.team_scores.find(
        (t) => t.team_number === me.initial_team_number,
      );
      const other = m.team_scores.find(
        (t) => t.team_number !== me.initial_team_number,
      );
      const known = profileOutcomes.get(m.id);
      const outcome =
        known === "win" || known === "loss" || known === "tie"
          ? known
          : matchOutcome(m, steam64Id);
      const stats = Object.fromEntries(
        STAT_KEYS.map((k) => [k, me[k]]),
      ) as MatchRow["stats"];
      return [
        {
          id: m.id,
          finished_at: m.finished_at,
          map_name: m.map_name,
          data_source: m.data_source,
          has_banned_player: m.has_banned_player,
          outcome,
          score:
            mine && other
              ? ([mine.score, other.score] as [number, number])
              : null,
          stats,
        },
      ];
    })
    .sort((a, b) => b.finished_at.localeCompare(a.finished_at));
}

/** Média móvel simples; null até haver `window` valores (nulos são ignorados na janela). */
export function movingAverage(
  values: (number | null)[],
  window = 5,
): (number | null)[] {
  return values.map((_, i) => {
    if (i < window - 1) return null;
    const slice = values
      .slice(i - window + 1, i + 1)
      .filter((v): v is number => v !== null);
    return slice.length
      ? slice.reduce((a, b) => a + b, 0) / slice.length
      : null;
  });
}
