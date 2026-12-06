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
