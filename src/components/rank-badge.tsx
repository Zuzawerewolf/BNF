import {
  formatPremier,
  premierTier,
  skillGroupName,
  skillGroupTier,
  type PremierTier,
  type SkillTier,
} from "@/lib/ranks";
import { cn } from "@/lib/utils";
import { describe } from "@/lib/metrics";

// Badges próprios (texto + cor), sem ícones oficiais da Valve. Seção 8.2.

const PREMIER_COLORS: Record<PremierTier, string> = {
  none: "bg-secondary text-muted-foreground",
  grey: "bg-zinc-500/20 text-zinc-300",
  lightblue: "bg-sky-400/20 text-sky-300",
  blue: "bg-blue-500/20 text-blue-300",
  purple: "bg-purple-500/20 text-purple-300",
  pink: "bg-pink-500/20 text-pink-300",
  red: "bg-red-500/20 text-red-300",
  gold: "bg-yellow-400/20 text-yellow-300",
};

export const SKILL_COLORS: Record<SkillTier, string> = {
  none: "bg-secondary text-muted-foreground",
  silver: "bg-zinc-400/20 text-zinc-300",
  gold: "bg-amber-500/20 text-amber-300",
  ak: "bg-sky-500/20 text-sky-300",
  eagle: "bg-indigo-500/20 text-indigo-300",
  supreme: "bg-purple-500/20 text-purple-300",
  global: "bg-yellow-400/20 text-yellow-300",
};

function faceitColor(level: number | null): string {
  if (!level) return "bg-secondary text-muted-foreground";
  if (level === 1) return "bg-zinc-400/20 text-zinc-300";
  if (level <= 3) return "bg-green-500/20 text-green-300";
  if (level <= 7) return "bg-yellow-400/20 text-yellow-300";
  if (level <= 9) return "bg-orange-500/20 text-orange-300";
  return "bg-red-500/20 text-red-300";
}

function Badge({
  label,
  value,
  color,
  title,
  size = "sm",
}: {
  label: string;
  value: string;
  color: string;
  title?: string;
  size?: "sm" | "lg";
}) {
  return (
    <span
      title={title && describe(title)}
      className={cn(
        "inline-flex flex-col rounded-md leading-tight",
        size === "sm" ? "px-2 py-1" : "px-4 py-3",
        color,
      )}
    >
      <span
        className={cn(
          "uppercase tracking-wide opacity-70",
          size === "sm" ? "text-[10px]" : "text-xs",
        )}
      >
        {label}
      </span>
      <span
        className={cn(
          "font-display font-bold tabular-nums",
          size === "sm" ? "text-base" : "text-3xl",
        )}
      >
        {value}
      </span>
    </span>
  );
}

type Size = { size?: "sm" | "lg" };
const NULL_COLOR = "bg-secondary text-muted-foreground";

export function PremierBadge({
  rating,
  size,
}: { rating: number | null } & Size) {
  return (
    <Badge
      label="Premier"
      value={formatPremier(rating)}
      color={PREMIER_COLORS[premierTier(rating)]}
      title="ranks.premier"
      size={size}
    />
  );
}

/** Competitivo por mapa ou Wingman (skill groups 1–18). */
export function SkillGroupBadge({
  label,
  rank,
  size,
}: { label: string; rank: number | null } & Size) {
  return (
    <Badge
      label={label}
      value={rank ? skillGroupName(rank) : "—"}
      color={SKILL_COLORS[skillGroupTier(rank)]}
      title={rank ? `${skillGroupName(rank)} (${rank})` : "Sem rank"}
      size={size}
    />
  );
}

export function FaceitBadge({
  level,
  elo,
  size,
}: { level: number | null; elo: number | null } & Size) {
  // faceit e faceit_elo vêm separados; um pode existir sem o outro
  const value =
    [level !== null && `Nv ${level}`, elo !== null && String(elo)]
      .filter(Boolean)
      .join(" · ") || "—";
  return (
    <Badge
      label="Faceit"
      value={value}
      color={
        level === null && elo === null ? NULL_COLOR : faceitColor(level ?? 1)
      }
      title="ranks.faceit_elo"
      size={size}
    />
  );
}

/** Valor do Leetify como vem da API, só arredondado para 2 casas (ex.: ranks.leetify). */
export function ValueBadge({
  label,
  value,
  field,
  size,
}: { label: string; value: number | null; field: string } & Size) {
  return (
    <Badge
      label={label}
      value={value === null ? "—" : value.toFixed(2)}
      color={value === null ? NULL_COLOR : "bg-primary/15 text-primary"}
      title={field}
      size={size}
    />
  );
}
