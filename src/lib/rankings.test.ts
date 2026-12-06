import { describe, expect, it } from "vitest";
import base from "../../fixtures/profile.json";
import { profileSchema, type LeetifyProfile } from "./leetify";
import { prettyMapName } from "./maps";
import { barWidth, buildRanking, RANKINGS, type RankPlayer } from "./rankings";
import {
  formatPremier,
  premierTier,
  skillGroupName,
  skillGroupTier,
} from "./ranks";

function player(id: string, set: (p: LeetifyProfile) => void): RankPlayer {
  const profile = profileSchema.parse(structuredClone(base));
  set(profile);
  return { id, name: id, profile, score: null };
}
const def = (id: string) => RANKINGS.find((r) => r.id === id)!;

describe("rankings", () => {
  it("Premier desc com nulos (sem rank) no fim", () => {
    const r = buildRanking(def("premier"), [
      player("a", (p) => (p.ranks.premier = null)),
      player("b", (p) => (p.ranks.premier = 15000)),
      player("c", (p) => (p.ranks.premier = 22841)),
    ]);
    expect(r.entries).toEqual([
      { id: "c", value: 22841 },
      { id: "b", value: 15000 },
      { id: "a", value: null },
    ]);
  });

  it("tempo de reação é asc (menor é melhor)", () => {
    const r = buildRanking(def("reaction"), [
      player("lento", (p) => (p.stats.reaction_time_ms = 700)),
      player("rapido", (p) => (p.stats.reaction_time_ms = 450)),
    ]);
    expect(r.entries.map((e) => e.id)).toEqual(["rapido", "lento"]);
  });

  it("ranking não leva a função get para o cliente", () => {
    const r = buildRanking(def("flash_friend"), []);
    expect(r.def).toEqual({
      id: "flash_friend",
      title: "Cega o próprio time",
      field: "stats.flashbang_hit_friend_per_flashbang",
      order: "desc",
      zoeira: true,
    });
  });
});

describe("barWidth", () => {
  it("8% no pior, 100% no melhor, inclusive com negativos e asc", () => {
    expect(barWidth(1.43, [1.43, -0.76], "desc")).toBe(100);
    expect(barWidth(-0.76, [1.43, -0.76], "desc")).toBe(8);
    expect(barWidth(450, [450, 700], "asc")).toBe(100);
    expect(barWidth(5, [5, 5], "desc")).toBe(100);
  });
});

describe("prettyMapName", () => {
  it.each([
    ["de_nuke", "Nuke"],
    ["de_dust2", "Dust II"],
    ["cs_office", "Office"],
    ["de_new_map", "New Map"],
    ["mirage", "Mirage"],
  ])("%s → %s", (m, n) => expect(prettyMapName(m)).toBe(n));
});

describe("ranks", () => {
  it("skill groups 1–18, 0 = Sem rank", () => {
    expect(skillGroupName(1)).toBe("Prata I");
    expect(skillGroupName(18)).toBe("Global Elite");
    expect(skillGroupName(0)).toBe("Sem rank");
    expect(skillGroupName(null)).toBe("Sem rank");
    expect(skillGroupName(19)).toBe("Sem rank");
    expect([0, 6, 7, 11, 15, 17, 18].map(skillGroupTier)).toEqual([
      "none",
      "silver",
      "gold",
      "ak",
      "eagle",
      "supreme",
      "global",
    ]);
  });

  it("faixas e formato do Premier", () => {
    expect(
      [null, 4999, 5000, 10000, 15000, 20000, 25000, 30000].map(premierTier),
    ).toEqual([
      "none",
      "grey",
      "lightblue",
      "blue",
      "purple",
      "pink",
      "red",
      "gold",
    ]);
    expect(formatPremier(22841)).toBe("22.841");
    expect(formatPremier(null)).toBe("—");
  });
});
