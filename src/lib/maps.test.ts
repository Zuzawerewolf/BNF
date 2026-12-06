import { describe, expect, it } from "vitest";
import { groupMapTotals } from "./maps";

describe("groupMapTotals", () => {
  it("soma os amigos, ignora mapas com menos de 3 partidas e ordena por winrate", () => {
    const t = groupMapTotals([
      [
        { map: "de_nuke", matches: 4, wins: 3 },
        { map: "de_train", matches: 2, wins: 2 },
        { map: "de_inferno", matches: 2, wins: 0 },
      ],
      [
        { map: "de_nuke", matches: 2, wins: 0 },
        { map: "de_inferno", matches: 2, wins: 1 },
      ],
    ]);
    expect(t.map((x) => [x.map, x.matches, x.wins])).toEqual([
      ["de_nuke", 6, 3],
      ["de_inferno", 4, 1],
    ]);
    // melhor = primeiro, maldito = último
    expect(t[0].winrate).toBe(0.5);
    expect(t.at(-1)!.winrate).toBe(0.25);
  });

  it("sem dados → lista vazia", () => {
    expect(groupMapTotals([])).toEqual([]);
  });
});
