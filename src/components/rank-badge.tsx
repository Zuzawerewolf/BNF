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
import { MapIcon } from "./map-icon";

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

/** Placa do Premier no estilo do CS2: duas faixas na esquerda e o número na cor da faixa. */
function PremierIcon({
  rating,
  height,
}: {
  rating: number | null;
  height: number;
}) {
  const c = PREMIER_HEX[premierTier(rating)];
  const text =
    rating === null ? "---" : Math.round(rating).toLocaleString("en-US");
  return (
    <svg
      viewBox="0 0 86 32"
      height={height}
      width={(height * 86) / 32}
      role="img"
      aria-label={`Premier ${formatPremier(rating)}`}
    >
      <path d="M6 0H86L80 32H0Z" fill="#141414" />
      <path d="M6 0H86L80 32H0Z" fill={c} fillOpacity="0.14" />
      <path d="M6 0H11L5 32H0Z" fill={c} />
      <path d="M14 0H19L13 32H8Z" fill={c} />
      <text
        x="50"
        y="23"
        textAnchor="middle"
        fontSize="21"
        fontStyle="italic"
        fontWeight="700"

        style={{
          fontFamily: "var(--font-display)",
          fill: `color-mix(in srgb, ${c} 75%, white)`,
        }}
      >
        {text}
      </text>
    </svg>
  );
}

function IconBadge({
  label,
  title,
  size = "sm",
  map,
  children,
}: {
  label: string;
  title: string;
  /** map_name: mostra o ícone do mapa ao lado do rótulo. */
  map?: string;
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
          "flex items-center gap-1 uppercase tracking-wide text-muted-foreground",
          size === "sm" ? "text-[10px]" : "text-xs",
        )}
      >
        {map && <MapIcon map={map} size={14} />}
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
  map,
  size = "sm",
}: { label: string; rank: number | null; map?: string } & Size) {
  const valid = rank !== null && rank >= 1 && rank <= 18;
  const kind = label === "Wingman" ? "wingman" : "skillgroup";
  const src = `/icons/skillgroups/${kind}${valid ? rank : "_none"}.svg`;
  const h = size === "sm" ? 20 : 40;
  return (
    <IconBadge
      label={label}
      title={label === "Wingman" ? "ranks.wingman" : "ranks.competitive"}
      size={size}
      map={map}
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
