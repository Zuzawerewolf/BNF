const KNOWN: Record<string, string> = {
  de_dust2: "Dust II",
};

/** "de_nuke" → "Nuke"; desconhecido: tira o prefixo e capitaliza. */
export function prettyMapName(map: string): string {
  if (KNOWN[map]) return KNOWN[map];
  const name = map.replace(/^[a-z]{1,3}_/i, "");
  return name
    .split("_")
    .filter(Boolean)
    .map((w) => w[0].toUpperCase() + w.slice(1))
    .join(" ");
}

export type GroupMapTotal = {
  map: string;
  matches: number;
  wins: number;
  winrate: number;
};

/**
 * Soma partidas e vitórias de todos os amigos por mapa (do /matches).
 * Número nosso, não do Leetify. Só entram mapas com pelo menos `minMatches`.
 */
export function groupMapTotals(
  perPlayer: { map: string; matches: number; wins: number }[][],
  minMatches = 3,
): GroupMapTotal[] {
  const sum = new Map<string, { matches: number; wins: number }>();
  for (const maps of perPlayer) {
    for (const m of maps) {
      const t = sum.get(m.map) ?? { matches: 0, wins: 0 };
      t.matches += m.matches;
      t.wins += m.wins;
      sum.set(m.map, t);
    }
  }
  return [...sum]
    .filter(([, t]) => t.matches >= minMatches)
    .map(([map, t]) => ({ map, ...t, winrate: t.wins / t.matches }))
    .sort(
      (a, b) =>
        b.winrate - a.winrate ||
        b.matches - a.matches ||
        a.map.localeCompare(b.map),
    );
}

/** Tipo da partida para o badge (seção 4.3; "hltv" visto na API real). */
export function matchTypeLabel(dataSource: string): string {
  if (dataSource === "matchmaking") return "Premier";
  if (dataSource === "matchmaking_competitive") return "Competitivo";
  if (dataSource === "hltv") return "HLTV";
  return dataSource;
}
