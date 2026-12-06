import {
  formatPremier,
  premierTier,
  skillGroupName,
  type PremierTier,
  type SkillTier,
} from "@/lib/ranks";
import Image from "next/image";
import { cn } from "@/lib/utils";
import { describe } from "@/lib/metrics";

// Ícones em public/icons (Premier desenhado aqui, com o número dentro e cor pela faixa).

export const SKILL_COLORS: Record<SkillTier, string> = {
  none: "bg-secondary text-muted-foreground",
  silver: "bg-zinc-400/20 text-zinc-300",
  gold: "bg-amber-500/20 text-amber-300",
  ak: "bg-sky-500/20 text-sky-300",
  eagle: "bg-indigo-500/20 text-indigo-300",
  supreme: "bg-purple-500/20 text-purple-300",
  global: "bg-yellow-400/20 text-yellow-300",
};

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

/** Cor do número e das faixas do Premier, pela faixa de rating (cores do CS2). */
const PREMIER_HEX: Record<PremierTier, string> = {
  none: "#6b7280",
  grey: "#b0c3d9",
  lightblue: "#8cc6ff",
  blue: "#6a7dff",
  purple: "#c166ff",
  pink: "#f03cff",
  red: "#eb4b4b",
  gold: "#ffd700",
};

/** Desenho de public/icons/premier/premier_rating_bg.svg com o número dentro. */
function PremierIcon({
  rating,
  height,
}: {
  rating: number | null;
  height: number;
}) {
  const c = PREMIER_HEX[premierTier(rating)];
  const [big, small] =
    rating === null
      ? ["---", ""]
      : (() => {
          const r = Math.round(rating);
          return r >= 1000
            ? [
                String(Math.floor(r / 1000)),
                "," + String(r % 1000).padStart(3, "0"),
              ]
            : [String(r), ""];
        })();
  return (
    <svg
      viewBox="0 0 178 64"
      height={height}
      width={(height * 178) / 64}
      role="img"
      aria-label={`Premier ${formatPremier(rating)}`}
    >
      <path d="M25 0H21L9 64H13L25 0Z" fill="#656565" />
      <path d="M178 0H34L22 64H166L178 0Z" fill="#5f5e5e" />
      <path
        d="M176.25 1.5H33.24L21.66 62.5H164.67L176.25 1.5Z"
        fill="#2b2a2a"
      />
      <path opacity="0.4" d="M46.11 4L54 4L40.89 61H33L46.11 4Z" fill={c} />
      <path d="M36.73 4L42 4L30.27 61H25L36.73 4Z" fill={c} />
      <path opacity="0.4" d="M56.87 4L72 4L59.13 61H44L56.87 4Z" fill={c} />
      <path opacity="0.4" d="M75.78 4L110 4L97.22 61H63L75.78 4Z" fill={c} />
      <path d="M18 0H27L18 64H3.25L18 0Z" fill="#3A3A3A" />
      <path d="M25 0H33L21 64H13L25 0Z" fill={c} />
      <path d="M12 0H20L8 64H0L12 0Z" fill={c} />
      <text
        x="104"
        y="45"
        textAnchor="middle"
        fill={c}
        fontStyle="italic"
        fontWeight="700"
        style={{ fontFamily: "var(--font-display)" }}
      >
        <tspan fontSize="42">{big}</tspan>
        {small && <tspan fontSize="28">{small}</tspan>}
      </text>
    </svg>
  );
}

function IconBadge({
  label,
  title,
  size = "sm",
  children,
}: {
  label: string;
  title: string;
  size?: "sm" | "lg";
  children: React.ReactNode;
}) {
  return (
    <span
      title={describe(title)}
      className={cn(
        "inline-flex flex-col gap-1 rounded-md bg-secondary leading-tight",
        size === "sm" ? "px-2 py-1" : "px-4 py-3",
      )}
    >
      <span
        className={cn(
          "uppercase tracking-wide text-muted-foreground",
          size === "sm" ? "text-[10px]" : "text-xs",
        )}
      >
        {label}
      </span>
      <span className="flex items-center gap-2">{children}</span>
    </span>
  );
}

export function PremierBadge({
  rating,
  size = "sm",
}: { rating: number | null } & Size) {
  return (
    <IconBadge label="Premier" title="ranks.premier" size={size}>
      <PremierIcon rating={rating} height={size === "sm" ? 24 : 48} />
    </IconBadge>
  );
}

/** Competitivo por mapa ou Wingman (skill groups 1–18), com o ícone da patente. */
export function SkillGroupBadge({
  label,
  rank,
  size = "sm",
}: { label: string; rank: number | null } & Size) {
  const valid = rank !== null && rank >= 1 && rank <= 18;
  const kind = label === "Wingman" ? "wingman" : "skillgroup";
  const src = `/icons/skillgroups/${kind}${valid ? rank : "_none"}.svg`;
  const h = size === "sm" ? 20 : 40;
  return (
    <IconBadge
      label={label}
      title={label === "Wingman" ? "ranks.wingman" : "ranks.competitive"}
      size={size}
    >
      <Image
        src={src}
        alt={valid ? skillGroupName(rank) : "Sem rank"}
        width={(h * 32) / 13}
        height={h}
        title={valid ? `${skillGroupName(rank)} (${rank})` : "Sem rank"}
      />
      {size === "lg" && (
        <span className="text-sm font-semibold">
          {valid ? skillGroupName(rank) : "—"}
        </span>
      )}
    </IconBadge>
  );
}

export function FaceitBadge({
  level,
  elo,
  size = "sm",
}: { level: number | null; elo: number | null } & Size) {
  // faceit e faceit_elo vêm separados; um pode existir sem o outro
  const lv = level !== null && level >= 1 && level <= 10 ? level : 0;
  const h = size === "sm" ? 24 : 44;
  return (
    <IconBadge label="Faceit" title="ranks.faceit_elo" size={size}>
      <Image
        src={`/icons/faceit/${lv}.svg`}
        alt={lv ? `Faceit nível ${lv}` : "Sem nível Faceit"}
        width={h}
        height={h}
      />
      <span
        className={cn(
          "font-display font-bold tabular-nums",
          size === "sm" ? "text-base" : "text-3xl",
        )}
      >
        {elo ?? "—"}
      </span>
    </IconBadge>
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
