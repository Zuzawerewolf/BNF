import { readFile } from "node:fs/promises";
import path from "node:path";
import pLimit from "p-limit";
import { z } from "zod";

// Schemas da Leetify Public API (fixtures/ + Swagger). looseObject = aceita campos novos.
// Os valores ficam exatamente como a API devolve: nada é renomeado nem reescalado.

const BASE = "https://api-public.cs-prod.leetify.com";
const CACHE_SECONDS = 28800; // 8 h, limite das diretrizes do Leetify
const TIMEOUT_MS = 10_000;
const MAX_ATTEMPTS = 3;

const num = z.number();
const numOrNull = z.number().nullable();

export const profileSchema = z.looseObject({
  privacy_mode: z.string(),
  winrate: num, // fração 0–1
  total_matches: num,
  first_match_date: z.string().nullable(),
  name: z.string(),
  bans: z.array(z.unknown()),
  steam64_id: z.string(),
  id: z.string().nullable(),
  ranks: z.looseObject({
    leetify: numOrNull,
    premier: numOrNull,
    faceit: numOrNull,
    faceit_elo: numOrNull,
    wingman: numOrNull,
    competitive: z.array(z.looseObject({ map_name: z.string(), rank: num })),
  }),
  rating: z.looseObject({
    aim: num,
    positioning: num,
    utility: num,
    clutch: num,
    opening: num,
    ct_leetify: num,
    t_leetify: num,
  }),
  // /v3/profile: precisão em 0–100 e tempo de reação em ms
  stats: z.looseObject({
    accuracy_enemy_spotted: num,
    accuracy_head: num,
    counter_strafing_good_shots_ratio: num,
    ct_opening_aggression_success_rate: num,
    ct_opening_duel_success_percentage: num,
    t_opening_aggression_success_rate: num,
    t_opening_duel_success_percentage: num,
    flashbang_hit_foe_avg_duration: num,
    flashbang_hit_foe_per_flashbang: num,
    flashbang_hit_friend_per_flashbang: num,
    flashbang_leading_to_kill: num,
    flashbang_thrown: num,
    he_foes_damage_avg: num,
    he_friends_damage_avg: num,
    preaim: num,
    reaction_time_ms: num,
    spray_accuracy: num,
    traded_deaths_success_percentage: num,
    trade_kill_opportunities_per_round: num,
    trade_kills_success_percentage: num,
    utility_on_death_avg: num,
  }),
  recent_matches: z.array(
    z.looseObject({
      id: z.string(),
      finished_at: z.string(),
      data_source: z.string(),
      outcome: z.string(), // "win" | "loss" | "tie"
      rank: num,
      // 11 → rank é rating Premier; 12 → skill group 1–18; null em partidas "hltv" (API real, fora do Swagger)
      rank_type: numOrNull,
      map_name: z.string(),
      leetify_rating: num,
      score: z.tuple([num, num]),
      preaim: num,
      reaction_time_ms: num,
      accuracy_enemy_spotted: num,
      accuracy_head: num,
      spray_accuracy: num,
    }),
  ),
  recent_teammates: z.array(
    z.looseObject({ steam64_id: z.string(), recent_matches_count: num }),
  ),
});

// /v3/profile/matches: precisão em FRAÇÃO 0–1 e reaction_time em SEGUNDOS
export const matchPlayerStatsSchema = z.looseObject({
  steam64_id: z.string(),
  name: z.string(),
  initial_team_number: num,
  mvps: num,
  score: num,
  total_kills: num,
  total_deaths: num,
  total_assists: num,
  kd_ratio: num,
  total_damage: num,
  dpr: num,
  total_hs_kills: num,
  rounds_count: num,
  rounds_won: num,
  rounds_lost: num,
  rounds_survived: num,
  rounds_survived_percentage: num,
  multi1k: num,
  multi2k: num,
  multi3k: num,
  multi4k: num,
  multi5k: num,
  leetify_rating: numOrNull,
  ct_leetify_rating: numOrNull,
  t_leetify_rating: numOrNull,
  preaim: num,
  reaction_time: num,
  accuracy: num,
  accuracy_enemy_spotted: num,
  accuracy_head: num,
  spray_accuracy: num,
  shots_fired: num,
  shots_fired_enemy_spotted: num,
  shots_hit_enemy_spotted: num,
  shots_hit_foe: num,
  shots_hit_foe_head: num,
  shots_hit_friend: num,
  shots_hit_friend_head: num,
  counter_strafing_shots_all: num,
  counter_strafing_shots_bad: num,
  counter_strafing_shots_good: num,
  counter_strafing_shots_good_ratio: num,
  flashbang_thrown: num,
  flashbang_hit_foe: num,
  flashbang_hit_friend: num,
  flashbang_leading_to_kill: num,
  flashbang_hit_foe_avg_duration: num,
  flash_assist: num,
  he_thrown: num,
  molotov_thrown: num,
  smoke_thrown: num,
  he_foes_damage_avg: num,
  he_friends_damage_avg: num,
  utility_on_death_avg: num,
  // trades vêm null em algumas partidas na API real (fora do Swagger)
  trade_kill_opportunities: numOrNull,
  trade_kill_attempts: numOrNull,
  trade_kills_succeed: numOrNull,
  trade_kill_attempts_percentage: numOrNull,
  trade_kills_success_percentage: numOrNull,
  trade_kill_opportunities_per_round: numOrNull,
  traded_death_opportunities: numOrNull,
  traded_death_attempts: numOrNull,
  traded_deaths_succeed: numOrNull,
  traded_death_attempts_percentage: numOrNull,
  traded_deaths_success_percentage: numOrNull,
  traded_deaths_opportunities_per_round: numOrNull,
});

export const matchSchema = z.looseObject({
  id: z.string(),
  finished_at: z.string(),
  data_source: z.string(), // "matchmaking_competitive" | "matchmaking" | ...
  map_name: z.string(),
  has_banned_player: z.boolean(),
  team_scores: z.array(z.looseObject({ team_number: num, score: num })),
  stats: z.array(matchPlayerStatsSchema),
});

export const matchesSchema = z.array(matchSchema);

export type LeetifyProfile = z.infer<typeof profileSchema>;
export type LeetifyMatch = z.infer<typeof matchSchema>;
export type LeetifyMatchPlayerStats = z.infer<typeof matchPlayerStatsSchema>;

export type LeetifyResult<T> =
  | { status: "ok"; data: T; fetchedAt: string }
  | { status: "not_found" | "private" | "error"; message: string };

// Todas as chamadas ao Leetify passam por aqui: no máximo 3 ao mesmo tempo.
const limit = pLimit(3);
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

class NotFound extends Error {}

type Raw = { body: unknown; fetchedAt: string };

async function request(pathname: string, steam64Id: string): Promise<Raw> {
  const url = `${BASE}${pathname}?steam64_id=${encodeURIComponent(steam64Id)}`;
  const headers: Record<string, string> = { accept: "application/json" };
  // Header conferido no Swagger: "_leetify_key" (ou "Authorization: Bearer <key>")
  const key = process.env.LEETIFY_API_KEY;
  if (key) headers._leetify_key = key;

  for (let attempt = 1; ; attempt++) {
    const res = await limit(() =>
      fetch(url, {
        headers,
        next: { revalidate: CACHE_SECONDS },
        signal: AbortSignal.timeout(TIMEOUT_MS),
      }),
    );
    if (res.status === 429 && attempt < MAX_ATTEMPTS) {
      await sleep(1000 * 2 ** (attempt - 1)); // 1 s, 2 s
      continue;
    }
    if (res.status === 404) throw new NotFound();
    if (!res.ok) throw new Error(`Leetify HTTP ${res.status} em ${pathname}`);
    // header "date" vem junto da resposta em cache → horário real da busca
    const date = res.headers.get("date");
    return {
      body: await res.json(),
      fetchedAt: new Date(date ?? Date.now()).toISOString(),
    };
  }
}

async function readFixture(file: string): Promise<unknown> {
  return JSON.parse(
    await readFile(path.join(process.cwd(), "fixtures", file), "utf8"),
  );
}

/** USE_FIXTURES=1: fixtures/{kind}.{id}.json, senão fixtures/{kind}.json se for do mesmo jogador. */
async function fromFixtures(
  kind: "profile" | "matches",
  steam64Id: string,
): Promise<Raw> {
  const fetchedAt = new Date().toISOString();
  try {
    return { body: await readFixture(`${kind}.${steam64Id}.json`), fetchedAt };
  } catch {
    const profile = (await readFixture("profile.json")) as {
      steam64_id?: string;
    };
    if (profile.steam64_id !== steam64Id) throw new NotFound();
    return { body: await readFixture(`${kind}.json`), fetchedAt };
  }
}

async function load<T>(
  kind: "profile" | "matches",
  pathname: string,
  steam64Id: string,
  schema: z.ZodType<T>,
): Promise<LeetifyResult<T>> {
  try {
    const raw =
      process.env.USE_FIXTURES === "1"
        ? await fromFixtures(kind, steam64Id)
        : await request(pathname, steam64Id);
    const parsed = schema.safeParse(raw.body);
    if (!parsed.success) {
      console.error(
        `[leetify] resposta inesperada de ${pathname} (${steam64Id})`,
        parsed.error,
      );
      return { status: "error", message: "Resposta inesperada do Leetify" };
    }
    return { status: "ok", data: parsed.data, fetchedAt: raw.fetchedAt };
  } catch (e) {
    if (e instanceof NotFound) {
      return {
        status: "not_found",
        message:
          "Sem conta no Leetify: o jogador precisa entrar uma vez em leetify.com com a Steam",
      };
    }
    console.error(`[leetify] falha em ${pathname} (${steam64Id})`, e);
    const timeout = e instanceof Error && e.name === "TimeoutError";
    return {
      status: "error",
      message: timeout
        ? "Leetify não respondeu a tempo"
        : "Erro ao consultar o Leetify",
    };
  }
}

export async function getProfile(
  steam64Id: string,
): Promise<LeetifyResult<LeetifyProfile>> {
  const r = await load("profile", "/v3/profile", steam64Id, profileSchema);
  if (r.status === "ok" && r.data.privacy_mode !== "public") {
    return {
      status: "private",
      message:
        "Perfil privado no Leetify: o jogador precisa deixar o perfil público nas configurações de privacidade",
    };
  }
  return r;
}

export function getMatches(
  steam64Id: string,
): Promise<LeetifyResult<LeetifyMatch[]>> {
  return load("matches", "/v3/profile/matches", steam64Id, matchesSchema);
}
