// Badges próprios (texto + cor), sem ícones oficiais da Valve. Seção 8.2.

export const SKILL_GROUPS = [
  "Prata I",
  "Prata II",
  "Prata III",
  "Prata IV",
  "Prata Elite",
  "Prata Elite Mestre",
  "Ouro I",
  "Ouro II",
  "Ouro III",
  "Ouro IV",
  "AK I",
  "AK II",
  "AK Cruzada",
  "Xerife",
  "Águia I",
  "Águia II",
  "Supremo",
  "Global Elite",
] as const;

export type SkillTier =
  "none" | "silver" | "gold" | "ak" | "eagle" | "supreme" | "global";

/** Competitivo/Wingman 1–18 → nome do skill group; 0 ou null = "Sem rank". */
export function skillGroupName(rank: number | null): string {
  return (rank && SKILL_GROUPS[rank - 1]) || "Sem rank";
}

export function skillGroupTier(rank: number | null): SkillTier {
  if (!rank || rank < 1 || rank > 18) return "none";
  if (rank <= 6) return "silver";
  if (rank <= 10) return "gold";
  if (rank <= 14) return "ak";
  if (rank <= 16) return "eagle";
  return rank === 17 ? "supreme" : "global";
}

export type PremierTier =
  "none" | "grey" | "lightblue" | "blue" | "purple" | "pink" | "red" | "gold";

/** Faixas de cor do Premier (seção 8.2). */
export function premierTier(rating: number | null): PremierTier {
  if (rating === null || !Number.isFinite(rating)) return "none";
  if (rating < 5000) return "grey";
  if (rating < 10000) return "lightblue";
  if (rating < 15000) return "blue";
  if (rating < 20000) return "purple";
  if (rating < 25000) return "pink";
  if (rating < 30000) return "red";
  return "gold";
}

/** 22841 → "22.841"; null → "—". */
export function formatPremier(rating: number | null): string {
  return rating === null ? "—" : Math.round(rating).toLocaleString("pt-BR");
}
