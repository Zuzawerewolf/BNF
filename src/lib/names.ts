/** Nome exibido: apelido do friends.json → personaname da Steam → nome no Leetify. */
export function displayName(...names: (string | null | undefined)[]): string {
  return names.find((n) => n?.trim())?.trim() ?? "?";
}

/** Iniciais para o avatar de fallback ("zinnk" → "Z", "Ana Lima" → "AL"). */
export function initials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  const letters = parts.length > 1 ? [parts[0], parts.at(-1)!] : parts;
  return letters.map((p) => [...p][0].toUpperCase()).join("") || "?";
}
