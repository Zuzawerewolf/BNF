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

  it("ignora partidas sem o ID (só dados do friends.json)", () => {
    expect(aggregateMatches(ms, FALLEN, new Map())).toEqual({
      maps: [],
      flashesPerRound: null,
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

    expect(
      data.players.map((p) => [p.steam64_id, p.status, p.position]),
    ).toEqual([
      [ZINNK, "ok", 1],
      [FALLEN, "not_found", null],
    ]);
    const z = data.players[0];
    expect(z.name).toBe("zinnk");
    expect(z.avatar).toBeNull();
    expect(z.score?.score).toBe(50);
    expect(z.profile?.sparkline).toHaveLength(10);
    expect(z.profile).not.toHaveProperty("recent_matches");
    // recent_teammates do fixture não estão no friends.json
    expect(z.profile?.teammates).toEqual([]);
    expect(data.rankings.every((r) => r.entries.length === 1)).toBe(true);
    expect(data.fetchedAt).not.toBeNull();
    // objeto enxuto: muito menor que os 258 KB de partidas
    expect(JSON.stringify(data).length).toBeLessThan(20_000);
  });
});
