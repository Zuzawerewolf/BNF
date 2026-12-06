import { cache } from "react";
import { getFriends } from "./friends";
import {
  getMatches,
  getProfile,
  type LeetifyMatch,
  type LeetifyProfile,
} from "./leetify";
import { buildRankings, type Ranking, type RankPlayer } from "./rankings";
import { computeGroupScores, type PlayerScore } from "./score";
import { displayName } from "./names";
import { getSteamPlayers } from "./steam";

export type Outcome = "win" | "loss" | "tie";

/** Agregado por mapa calculado das partidas do /matches (número nosso, não do Leetify). */
export type MapStat = {
  map: string;
  matches: number;
  wins: number;
  /** Média de leetify_rating das partidas (nulos ignorados). */
  avgLeetifyRating: number | null;
  /** Média de kd_ratio das partidas. */
  avgKd: number;
};

const PROFILE_KEYS = [
  "privacy_mode",
  "winrate",
  "total_matches",
  "first_match_date",
  "name",
  "bans",
  "steam64_id",
  "id",
  "ranks",
  "rating",
  "stats",
] as const;

/** Perfil enxuto: campos conhecidos do /v3/profile; recent_matches vira sparkline. */
export type PlayerProfile = Pick<
  LeetifyProfile,
  (typeof PROFILE_KEYS)[number]
> & {
  /** leetify_rating das últimas 10 partidas, da mais antiga para a mais nova. */
  sparkline: number[];
  /** Só os parceiros que estão no friends.json. */
  teammates: { steam64_id: string; recent_matches_count: number }[];
};

export type GroupPlayer = {
  steam64_id: string;
  name: string;
  avatar: string | null;
  leetifyUrl: string;
  steamUrl: string;
  status: "ok" | "not_found" | "private" | "error";
  message?: string;
  /** Posição pela Nota do Grupo (só jogadores disponíveis). */
  position: number | null;
  profile: PlayerProfile | null;
  score: PlayerScore | null;
  maps: MapStat[];
  /** Σ flashbang_thrown / Σ rounds_count das últimas `matches` partidas (nosso). */
  flashesPerRound: { value: number; matches: number } | null;
  /** Σ total_kills / Σ total_deaths das últimas `matches` partidas (nosso; o /profile não tem K/D). */
  kd: { value: number; matches: number } | null;
  /** Período do histórico (/matches): datas da partida mais antiga e da mais nova. */
  history: { matches: number; from: string; to: string } | null;
};

export type GroupData = {
  /** Ordenado pela Nota do Grupo; indisponíveis no fim. */
  players: GroupPlayer[];
  rankings: Ranking[];
  /** Horário da busca mais antiga (base do "Atualizado há X h"). */
  fetchedAt: string | null;
};

/** Período coberto pelo histórico do grupo: da partida mais antiga à mais nova. */
export function groupPeriod(players: GroupPlayer[]) {
  const hs = players.flatMap((p) => (p.history ? [p.history] : []));
  if (!hs.length) return null;
  const t = (s: string) => Date.parse(s);
  return {
    from: hs.reduce((a, h) => (t(h.from) < t(a) ? h.from : a), hs[0].from),
    to: hs.reduce((a, h) => (t(h.to) > t(a) ? h.to : a), hs[0].to),
    maxMatches: Math.max(...hs.map((h) => h.matches)),
  };
}

/** Resultado da partida para o jogador: o placar do time dele contra o outro. */
export function matchOutcome(
  match: LeetifyMatch,
  steam64Id: string,
): Outcome | null {
  const me = match.stats.find((s) => s.steam64_id === steam64Id);
  if (!me) return null;
  const mine = match.team_scores.find(
    (t) => t.team_number === me.initial_team_number,
  );
  const other = match.team_scores.find(
    (t) => t.team_number !== me.initial_team_number,
  );
  if (!mine || !other) return null;
  return mine.score > other.score
    ? "win"
    : mine.score < other.score
      ? "loss"
      : "tie";
}

const mean = (xs: number[]) =>
  xs.length ? xs.reduce((a, b) => a + b, 0) / xs.length : null;

export function aggregateMatches(
  matches: LeetifyMatch[],
  steam64Id: string,
  profileOutcomes: Map<string, string>,
) {
  const byMap = new Map<
    string,
    { wins: number; ratings: number[]; kds: number[]; n: number }
  >();
  let flashes = 0;
  let rounds = 0;
  let counted = 0;
  let kills = 0;
  let deaths = 0;
  let from: string | null = null;
  let to: string | null = null;
  for (const m of matches) {
    // Só os stats do próprio ID do friends.json (seção 4.3)
    const me = m.stats.find((s) => s.steam64_id === steam64Id);
    if (!me) continue;
    counted++;
    flashes += me.flashbang_thrown;
    rounds += me.rounds_count;
    kills += me.total_kills;
    deaths += me.total_deaths;
    if (!from || Date.parse(m.finished_at) < Date.parse(from))
      from = m.finished_at;
    if (!to || Date.parse(m.finished_at) > Date.parse(to)) to = m.finished_at;
    // O perfil já traz o resultado pronto; o placar é o fallback
    const outcome = profileOutcomes.get(m.id) ?? matchOutcome(m, steam64Id);
    const agg = byMap.get(m.map_name) ?? {
      wins: 0,
      ratings: [],
      kds: [],
      n: 0,
    };
    agg.n++;
    if (outcome === "win") agg.wins++;
    if (me.leetify_rating !== null) agg.ratings.push(me.leetify_rating);
    agg.kds.push(me.kd_ratio);
    byMap.set(m.map_name, agg);
  }
  const maps: MapStat[] = [...byMap]
    .map(([map, a]) => ({
      map,
      matches: a.n,
      wins: a.wins,
      avgLeetifyRating: mean(a.ratings),
      avgKd: mean(a.kds) ?? 0,
    }))
    .sort((a, b) => b.matches - a.matches || a.map.localeCompare(b.map));
  return {
    maps,
    flashesPerRound:
      rounds > 0 ? { value: flashes / rounds, matches: counted } : null,
    kd: deaths > 0 ? { value: kills / deaths, matches: counted } : null,
    history: from && to ? { matches: counted, from, to } : null,
  };
}

function slimProfile(p: LeetifyProfile, friendIds: Set<string>): PlayerProfile {
  const { recent_matches, recent_teammates } = p;
  const sparkline = [...recent_matches]
    .sort((a, b) => a.finished_at.localeCompare(b.finished_at))
    .slice(-10)
    .map((m) => m.leetify_rating);
  const teammates = recent_teammates
    .filter((t) => friendIds.has(t.steam64_id))
    .map(({ steam64_id, recent_matches_count }) => ({
      steam64_id,
      recent_matches_count,
    }));
  const core = Object.fromEntries(PROFILE_KEYS.map((k) => [k, p[k]])) as Pick<
    LeetifyProfile,
    (typeof PROFILE_KEYS)[number]
  >;
  return { ...core, sparkline, teammates };
}

/** Junta friends.json + Leetify + Steam num objeto enxuto para a UI. */
export const getGroupData = cache(async (): Promise<GroupData> => {
  const friends = await getFriends();
  const ids = friends.map((f) => f.steam64_id);
  const friendIds = new Set(ids);
  const [steam, results] = await Promise.all([
    getSteamPlayers(ids),
    Promise.all(
      ids.map(
        async (id) => [await getProfile(id), await getMatches(id)] as const,
      ),
    ),
  ]);

  const profiles = new Map<string, LeetifyProfile>();
  results.forEach(
    ([p], i) => p.status === "ok" && profiles.set(ids[i], p.data),
  );
  const scores = computeGroupScores(profiles);

  const players: GroupPlayer[] = friends.map((f, i) => {
    const [p, m] = results[i];
    const id = f.steam64_id;
    const profile = p.status === "ok" ? p.data : null;
    const outcomes = new Map(
      profile?.recent_matches.map((r) => [r.id, r.outcome]),
    );
    const agg =
      profile && m.status === "ok"
        ? aggregateMatches(m.data, id, outcomes)
        : { maps: [], flashesPerRound: null, kd: null, history: null };
    const s = steam.get(id);
    return {
      steam64_id: id,
      name: displayName(f.nome, s?.personaname, profile?.name),
      avatar: s?.avatar ?? null,
      leetifyUrl: `https://leetify.com/app/profile/${id}`,
      steamUrl: f.steam_url ?? `https://steamcommunity.com/profiles/${id}`,
      status: p.status,
      message: p.status === "ok" ? undefined : p.message,
      position: null,
      profile: profile && slimProfile(profile, friendIds),
      score: scores.get(id) ?? null,
      ...agg,
    };
  });

  const rankPlayers: RankPlayer[] = players.flatMap((pl) => {
    const profile = profiles.get(pl.steam64_id);
    return profile
      ? [
          {
            id: pl.steam64_id,
            name: pl.name,
            profile,
            score: pl.score?.score ?? null,
          },
        ]
      : [];
  });
  const rankings = buildRankings(rankPlayers);
  const order = rankings
    .find((r) => r.def.id === "nota")!
    .entries.map((e) => e.id);
  order.forEach((id, i) => {
    players.find((p) => p.steam64_id === id)!.position = i + 1;
  });
  players.sort(
    (a, b) =>
      (a.position ?? Infinity) - (b.position ?? Infinity) ||
      a.name.localeCompare(b.name, "pt-BR"),
  );

  const times = results
    .flatMap(([p, m]) => [p, m])
    .flatMap((r) => (r.status === "ok" ? [r.fetchedAt] : []))
    .sort();

  return { players, rankings, fetchedAt: times[0] ?? null };
});
