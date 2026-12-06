import { describe, expect, it } from "vitest";
import { hasFixtures, matchesFixture } from "@/test/data";
import type { LeetifyMatch } from "./leetify";
import { matchTypeLabel } from "./maps";
import { movingAverage, toMatchRows } from "./match";

const ZINNK = "76561198344311994";

describe("movingAverage", () => {
  it("janela de 5, null antes de completar e ignora nulos", () => {
    expect(movingAverage([1, 2, 3, 4, 5, 6])).toEqual([
      null,
      null,
      null,
      null,
      3,
      4,
    ]);
    expect(movingAverage([1, null, 3, null, 5])).toEqual([
      null,
      null,
      null,
      null,
      3,
    ]);
  });
});

describe("matchTypeLabel", () => {
  it.each([
    ["matchmaking", "Premier"],
    ["matchmaking_competitive", "Competitivo"],
    ["hltv", "HLTV"],
    ["faceit", "faceit"],
  ])("%s → %s", (d, l) => expect(matchTypeLabel(d)).toBe(l));
});

describe.skipIf(!hasFixtures)("toMatchRows (fixtures/ local)", () => {
  const ms = matchesFixture as LeetifyMatch[];

  it("mais nova primeiro, placar do ponto de vista do jogador", () => {
    const rows = toMatchRows(ms, ZINNK, new Map());
    expect(rows).toHaveLength(100);
    expect(rows[0].finished_at >= rows[1].finished_at).toBe(true);
    for (const r of rows) {
      const [a, b] = r.score!;
      expect(r.outcome).toBe(a > b ? "win" : a < b ? "loss" : "tie");
    }
  });

  it("outro ID → nenhuma partida", () => {
    expect(toMatchRows(ms, "76561197960690195", new Map())).toEqual([]);
  });
});
