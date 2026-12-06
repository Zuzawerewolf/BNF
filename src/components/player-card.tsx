import Link from "next/link";
import type { GroupPlayer } from "@/lib/group";
import { fmt, fmtInt, fmtWinrate } from "@/lib/format";
import { GroupScore } from "./group-score";
import { PlayerAvatar } from "./player-avatar";
import {
  FaceitBadge,
  PremierBadge,
  SkillGroupBadge,
  ValueBadge,
} from "./rank-badge";
import { Sparkline } from "./sparkline";
import { ViewOnLeetify } from "./view-on-leetify";

function MiniStat({
  label,
  value,
  field,
}: {
  label: string;
  value: string;
  field: string;
}) {
  return (
    <div title={field}>
      <dt className="text-[10px] uppercase tracking-wide text-muted-foreground">
        {label}
      </dt>
      <dd className="font-display text-lg font-bold tabular-nums">{value}</dd>
    </div>
  );
}

/** Card da aba Geral (seção 8.4). O card inteiro leva para /player/{id}. */
export function PlayerCard({ player }: { player: GroupPlayer }) {
  const { profile, score } = player;
  if (!profile) return null;
  const { ranks, rating } = profile;
  return (
    <article className="relative flex flex-col gap-4 rounded-xl bg-card p-4 ring-1 ring-border transition hover:ring-primary/50">
      <header className="flex items-center gap-3">
        <PlayerAvatar src={player.avatar} name={player.name} />
        <div className="min-w-0 flex-1">
          <h2 className="truncate font-semibold">
            {/* link esticado: cobre o card todo; ⓘ e View on Leetify ficam por cima (z-10) */}
            <Link
              href={`/player/${player.steam64_id}`}
              className="after:absolute after:inset-0 after:rounded-xl"
            >
              {player.name}
            </Link>
          </h2>
        </div>
        <span className="font-display text-2xl font-bold text-muted-foreground">
          #{player.position}
        </span>
      </header>

      <GroupScore score={score} playerName={player.name} />

      <div className="flex flex-wrap gap-1.5">
        <ValueBadge
          label="Leetify"
          value={ranks.leetify}
          field="ranks.leetify"
        />
        <PremierBadge rating={ranks.premier} />
        <FaceitBadge level={ranks.faceit} elo={ranks.faceit_elo} />
        <SkillGroupBadge label="Wingman" rank={ranks.wingman} />
      </div>

      <dl className="grid grid-cols-3 gap-2">
        <MiniStat
          label="K/D Ratio"
          value={fmt(player.kd?.value ?? null, 2)}
          field={`Σ total_kills / Σ total_deaths das últimas ${player.kd?.matches ?? 0} partidas (cálculo nosso)`}
        />
        <MiniStat label="Aim" value={fmt(rating.aim)} field="rating.aim" />
        <MiniStat
          label="Matches"
          value={fmtInt(profile.total_matches)}
          field="total_matches"
        />
        <MiniStat
          label="Winrate"
          value={fmtWinrate(profile.winrate)}
          field="winrate"
        />
        <MiniStat
          label="Preaim"
          value={fmt(profile.stats.preaim)}
          field="stats.preaim"
        />
        <MiniStat
          label="Reaction"
          value={
            profile.stats.reaction_time_ms === null
              ? "—"
              : `${fmt(profile.stats.reaction_time_ms, 0)} ms`
          }
          field="stats.reaction_time_ms"
        />
        <MiniStat
          label="Positioning"
          value={fmt(rating.positioning)}
          field="rating.positioning"
        />
        <MiniStat
          label="Utility"
          value={fmt(rating.utility)}
          field="rating.utility"
        />
        <MiniStat
          label="Clutching"
          value={fmt(rating.clutch, 4)}
          field="rating.clutch"
        />
      </dl>

      <footer className="mt-auto flex items-end justify-between gap-2">
        <div>
          <p className="mb-1 whitespace-nowrap text-[10px] uppercase tracking-wide text-muted-foreground">
            Rating · últimas {profile.sparkline.length}
          </p>
          <Sparkline values={profile.sparkline} width={100} />
        </div>
        <ViewOnLeetify steam64Id={player.steam64_id} />
      </footer>
    </article>
  );
}
