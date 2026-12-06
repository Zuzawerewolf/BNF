import { existsSync, readFileSync } from "node:fs";
import path from "node:path";
import type { LeetifyProfile } from "@/lib/leetify";

// Dados reais do Leetify ficam só na máquina (fixtures/ está no .gitignore).
// Testes que dependem deles usam `hasFixtures` e são pulados quando faltam.
function readFixture(file: string): unknown {
  const p = path.join(process.cwd(), "fixtures", file);
  return existsSync(p) ? JSON.parse(readFileSync(p, "utf8")) : null;
}
export const profileFixture = readFixture("profile.json");
export const matchesFixture = readFixture("matches.json");
export const hasFixtures = profileFixture !== null && matchesFixture !== null;

/** Perfil inventado (valores fictícios, mesmos campos da API) para testes de cálculo. */
export function makeProfile(): LeetifyProfile {
  return {
    privacy_mode: "public",
    winrate: 0.5,
    total_matches: 100,
    first_match_date: "2024-01-01T00:00:00.000Z",
    name: "teste",
    bans: [],
    steam64_id: "76561190000000001",
    id: "00000000-0000-0000-0000-000000000001",
    ranks: {
      leetify: 1,
      premier: null,
      faceit: null,
      faceit_elo: null,
      wingman: 10,
      renown: null,
      competitive: [{ map_name: "de_nuke", rank: 12 }],
    },
    rating: {
      aim: 60,
      positioning: 50,
      utility: 40,
      clutch: 0.1,
      opening: 0.01,
      ct_leetify: 0.01,
      t_leetify: -0.01,
    },
    stats: {
      accuracy_enemy_spotted: 40,
      accuracy_head: 20,
      counter_strafing_good_shots_ratio: 75,
      ct_opening_aggression_success_rate: 40,
      ct_opening_duel_success_percentage: 45,
      t_opening_aggression_success_rate: 35,
      t_opening_duel_success_percentage: 40,
      flashbang_hit_foe_avg_duration: 2.5,
      flashbang_hit_foe_per_flashbang: 0.5,
      flashbang_hit_friend_per_flashbang: 0.3,
      flashbang_leading_to_kill: 4,
      flashbang_thrown: 5,
      he_foes_damage_avg: 9,
      he_friends_damage_avg: 0.5,
      preaim: 12,
      reaction_time_ms: 600,
      spray_accuracy: 40,
      traded_deaths_success_percentage: 40,
      trade_kill_opportunities_per_round: 0.3,
      trade_kills_success_percentage: 50,
      utility_on_death_avg: 500,
    },
    recent_matches: Array.from({ length: 12 }, (_, i) => ({
      id: `m${i}`,
      finished_at: `2026-11-${String(10 + i).padStart(2, "0")}T20:00:00.000Z`,
      data_source: "matchmaking",
      outcome: i % 2 ? "win" : "loss",
      rank: 15000,
      rank_type: 11,
      map_name: "de_nuke",
      leetify_rating: (i - 6) / 100,
      score: [13, 10] as [number, number],
      preaim: 12,
      reaction_time_ms: 600,
      accuracy_enemy_spotted: 40,
      accuracy_head: 20,
      spray_accuracy: 40,
    })),
    recent_teammates: [],
  };
}
