import { describe, expect, it } from "vitest";
import base from "../../fixtures/profile.json";
import { SCORE_COMPONENTS } from "@/config/score";
import { profileSchema, type LeetifyProfile } from "./leetify";
import { buildRanking, RANKINGS, type RankPlayer } from "./rankings";
import { computeGroupScores } from "./score";

type Patch = {
  leetify?: number | null;
  aim?: number;
  winrate?: number;
  total_matches?: number;
};
function profile(patch: Patch = {}): LeetifyProfile {
  const p = profileSchema.parse(structuredClone(base));
  if ("leetify" in patch) p.ranks.leetify = patch.leetify!;
  if (patch.aim !== undefined) p.rating.aim = patch.aim;
  if (patch.winrate !== undefined) p.winrate = patch.winrate;
  if (patch.total_matches !== undefined) p.total_matches = patch.total_matches;
  return p;
}

describe("Nota do Grupo (6.4)", () => {
  it("pesos somam 100%", () => {
    const total = SCORE_COMPONENTS.reduce((s, c) => s + c.weight, 0);
    expect(total).toBeCloseTo(1);
  });

  it("grupo de 1 jogador → 50", () => {
    const s = computeGroupScores(new Map([["a", profile()]]));
    expect(s.get("a")!.score).toBe(50);
  });

  it("empate em todos os valores → todos 50", () => {
    const s = computeGroupScores(
      new Map([
        ["a", profile()],
        ["b", profile()],
        ["c", profile()],
      ]),
    );
    expect([...s.values()].map((x) => x.score)).toEqual([50, 50, 50]);
  });

  it("min–max no grupo: melhor em tudo → 100, pior → 0", () => {
    const best = profile({ leetify: 5, aim: 90, winrate: 0.9 });
    Object.assign(best.rating, {
      positioning: 90,
      utility: 90,
      clutch: 1,
      opening: 1,
    });
    best.stats.trade_kills_success_percentage = 90;
    const worst = profile({ leetify: -5, aim: 10, winrate: 0.1 });
    Object.assign(worst.rating, {
      positioning: 10,
      utility: 10,
      clutch: 0,
      opening: 0,
    });
    worst.stats.trade_kills_success_percentage = 10;
    const s = computeGroupScores(
      new Map([
        ["best", best],
        ["worst", worst],
      ]),
    );
    expect(s.get("best")!.score).toBe(100);
    expect(s.get("worst")!.score).toBe(0);
  });

  it("componente nulo redistribui o peso entre os presentes", () => {
    // só o leetify difere; "a" não tem leetify → todos os outros componentes empatados (50)
    const s = computeGroupScores(
      new Map([
        ["a", profile({ leetify: null })],
        ["b", profile({ leetify: 2 })],
        ["c", profile({ leetify: 1 })],
      ]),
    );
    const a = s.get("a")!;
    expect(a.score).toBe(50);
    const leet = a.components.find((c) => c.id === "leetify")!;
    expect(leet).toMatchObject({
      raw: null,
      normalized: null,
      effectiveWeight: 0,
    });
    const weights = a.components.reduce((t, c) => t + c.effectiveWeight, 0);
    expect(weights).toBeCloseTo(1);
    // b é o melhor em leetify (100 × 25%) + 50 no resto (× 75%) = 62.5
    expect(s.get("b")!.score).toBe(62.5);
    expect(s.get("c")!.score).toBe(37.5);
  });

  it("contribuições somam a nota (barra empilhada)", () => {
    const s = computeGroupScores(
      new Map([
        ["a", profile({ aim: 80, winrate: 0.6 })],
        ["b", profile({ aim: 40, winrate: 0.4 })],
      ]),
    );
    for (const x of s.values()) {
      const sum = x.components.reduce((t, c) => t + c.contribution, 0);
      expect(Math.round(sum * 10) / 10).toBe(x.score);
    }
  });

  it("valores brutos do Leetify ficam intactos", () => {
    const p = profile();
    const s = computeGroupScores(new Map([["a", p]]));
    const aim = s.get("a")!.components.find((c) => c.id === "aim")!;
    expect(aim.raw).toBe(base.rating.aim);
  });

  it('menos de 10 partidas → selo "poucos dados"', () => {
    const s = computeGroupScores(
      new Map([
        ["a", profile({ total_matches: 9 })],
        ["b", profile({ total_matches: 10 })],
      ]),
    );
    expect(s.get("a")!.lowData).toBe(true);
    expect(s.get("b")!.lowData).toBe(false);
  });

  it("ordem estável: desempate por ranks.leetify, depois pelo nome", () => {
    const nota = RANKINGS.find((r) => r.id === "nota")!;
    const players: RankPlayer[] = [
      { id: "1", name: "Zé", profile: profile({ leetify: 1 }), score: 50 },
      { id: "2", name: "Ana", profile: profile({ leetify: 1 }), score: 50 },
      { id: "3", name: "Bia", profile: profile({ leetify: 3 }), score: 50 },
      { id: "4", name: "Caio", profile: profile({ leetify: null }), score: 50 },
      { id: "5", name: "Duda", profile: profile(), score: 70 },
    ];
    const ids = (ps: RankPlayer[]) =>
      buildRanking(nota, ps).entries.map((e) => e.id);
    expect(ids(players)).toEqual(["5", "3", "2", "1", "4"]);
    expect(ids([...players].reverse())).toEqual(["5", "3", "2", "1", "4"]);
  });
});
