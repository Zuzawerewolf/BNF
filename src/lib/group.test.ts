import { afterEach, describe, expect, it, vi } from "vitest";
import { hasFixtures, matchesFixture, profileFixture } from "@/test/data";
import { aggregateMatches, getGroupData, matchOutcome } from "./group";
import type { LeetifyMatch } from "./leetify";

const ZINNK = "76561198344311994";
const FALLEN = "76561197960690195";
const ms = (matchesFixture ?? []) as LeetifyMatch[];
const profile = profileFixture as {
  recent_matches: { id: string; outcome: string }[];
};

afterEach(() => {
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
});

describe.skipIf(!hasFixtures)("matchOutcome", () => {
  it("bate com recent_matches[].outcome do perfil em todas as partidas", () => {
    const expected = new Map(
      profile.recent_matches.map((r) => [r.id, r.outcome]),
    );
    for (const m of ms) expect(matchOutcome(m, ZINNK)).toBe(expected.get(m.id));
  });

  it("ID que não está nos stats → null", () => {
    expect(matchOutcome(ms[0], FALLEN)).toBeNull();
  });
});

describe.skipIf(!hasFixtures)("aggregateMatches", () => {
  it("flashes por round = Σ flashbang_thrown / Σ rounds_count", () => {
    const { flashesPerRound } = aggregateMatches(ms, ZINNK, new Map());
    const f = ms.reduce((s, m) => s + m.stats[0].flashbang_thrown, 0);
    const r = ms.reduce((s, m) => s + m.stats[0].rounds_count, 0);
    expect(flashesPerRound).toEqual({ value: f / r, matches: 100 });
  });

  it("K/D = Σ total_kills / Σ total_deaths", () => {
    const { kd } = aggregateMatches(ms, ZINNK, new Map());
    const k = ms.reduce((s, m) => s + m.stats[0].total_kills, 0);
    const d = ms.reduce((s, m) => s + m.stats[0].total_deaths, 0);
    expect(kd).toEqual({ value: k / d, matches: 100 });
  });

  it("período = partida mais antiga → mais nova", () => {
    const { history } = aggregateMatches(ms, ZINNK, new Map());
    const ts = ms.map((m) => Date.parse(m.finished_at));
    expect(Date.parse(history!.from)).toBe(Math.min(...ts));
    expect(Date.parse(history!.to)).toBe(Math.max(...ts));
  });

  it("ignora partidas sem o ID (só dados do friends.json)", () => {
    expect(aggregateMatches(ms, FALLEN, new Map())).toEqual({
      maps: [],
      flashesPerRound: null,
      kd: null,
      history: null,
    });
  });

  it("por mapa: partidas, vitórias e médias", () => {
    const { maps } = aggregateMatches(ms, ZINNK, new Map());
    expect(maps.reduce((s, m) => s + m.matches, 0)).toBe(100);
    const nuke = ms.filter((m) => m.map_name === "de_nuke");
    const stat = maps.find((m) => m.map === "de_nuke")!;
    expect(stat.matches).toBe(nuke.length);
    expect(stat.wins).toBe(
      nuke.filter((m) => matchOutcome(m, ZINNK) === "win").length,
    );
    expect(stat.avgKd).toBeCloseTo(
      nuke.reduce((s, m) => s + m.stats[0].kd_ratio, 0) / nuke.length,
    );
  });
});

describe.skipIf(!hasFixtures)("getGroupData (USE_FIXTURES=1)", () => {
  it("monta o grupo sem quebrar com perfil indisponível", async () => {
    vi.stubEnv("USE_FIXTURES", "1");
    vi.stubEnv("STEAM_API_KEY", "");
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>(async () => new Response("", { status: 500 })),
    );
    const data = await getGroupData();

    // com fixtures só o zinnk tem dados; os outros aparecem indisponíveis, no fim
    expect(data.players[0]).toMatchObject({
      steam64_id: ZINNK,
      status: "ok",
      position: 1,
    });
    const rest = data.players.slice(1);
    expect(
      rest.every((p) => p.status === "not_found" && p.position === null),
    ).toBe(true);
    const z = data.players[0];
    expect(z.name).toBe("zinnk");
    expect(z.avatar).toBeNull();
    expect(z.score?.score).toBe(50);
    expect(z.profile?.sparkline).toHaveLength(10);
    expect(z.profile).not.toHaveProperty("recent_matches");
    // duplas: só parceiros que estão no friends.json
    const ids = new Set(data.players.map((p) => p.steam64_id));
    expect(z.profile?.teammates.every((t) => ids.has(t.steam64_id))).toBe(true);
    expect(data.rankings.every((r) => r.entries.length === 1)).toBe(true);
    expect(data.fetchedAt).not.toBeNull();
    // objeto enxuto: muito menor que os 258 KB de partidas
    expect(JSON.stringify(data).length).toBeLessThan(20_000);
  });
});
