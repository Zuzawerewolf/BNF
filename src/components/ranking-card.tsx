import { fmt, fmtWinrate } from "@/lib/format";
import type { GroupPlayer } from "@/lib/group";
import { barWidth, type Ranking } from "@/lib/rankings";
import { describe } from "@/lib/metrics";
import { formatPremier } from "@/lib/ranks";
import { cn } from "@/lib/utils";
import { ScoreInfo } from "./group-score";
import { PlayerAvatar } from "./player-avatar";

/** Exibição de cada ranking: só arredonda, nunca reescala o valor do Leetify. */
const FORMAT: Record<string, (v: number) => string> = {
  nota: (v) => fmt(v, 1),
  leetify: (v) => v.toFixed(2),
  premier: formatPremier,
  faceit: (v) => String(v),
  flash_thrown: (v) => fmt(v, 2),
  flash_hit: (v) => fmt(v, 2),
  flash_kill: (v) => fmt(v, 2),
  flash_friend: (v) => fmt(v, 2),
  reaction: (v) => `${fmt(v, 0)} ms`,
  winrate: fmtWinrate,
};
const format = (id: string, v: number | null) =>
  v === null ? (id === "premier" ? "sem rank" : "—") : (FORMAT[id] ?? fmt)(v);

const PODIUM = ["text-yellow-300", "text-zinc-300", "text-amber-600"];

export function RankingCard({
  ranking,
  players,
}: {
  ranking: Ranking;
  players: Map<string, GroupPlayer>;
}) {
  const { def, entries } = ranking;
  const values = entries.flatMap((e) => (e.value === null ? [] : [e.value]));
  return (
    <section className="rounded-xl bg-card p-4 ring-1 ring-border">
      <header className="mb-3 flex items-start justify-between gap-2">
        <div>
          <h2 className="font-semibold" title={describe(def.field)}>
            {def.title}
          </h2>
          <p className="font-mono text-[11px] text-muted-foreground">
            {def.field === "nota"
              ? "métrica própria, não é do Leetify"
              : def.field}
            {def.order === "asc" && " · menor é melhor"}
          </p>
        </div>
        {def.field === "nota" && <ScoreInfo />}
      </header>
      <ol className="space-y-2">
        {entries.map((e, i) => {
          const p = players.get(e.id);
          if (!p) return null;
          // Zoeira: o 1º do ranking é quem leva o selo (ex.: quem mais cega o time)
          const shame = def.zoeira && i === 0 && e.value !== null;
          return (
            <li key={e.id} className="flex items-center gap-2">
              <span
                className={cn(
                  "w-6 shrink-0 text-right font-display text-lg font-bold text-muted-foreground",
                  e.value !== null && !def.zoeira && PODIUM[i],
                )}
              >
                {i + 1}
              </span>
              <PlayerAvatar src={p.avatar} name={p.name} size={28} />
              <div className="min-w-0 flex-1">
                <div className="flex items-baseline justify-between gap-2 text-sm">
                  <span className="truncate">
                    {p.name}
                    {shame && (
                      <span className="ml-1.5 rounded bg-loss/20 px-1.5 py-0.5 text-[10px] font-semibold uppercase text-loss">
                        pior
                      </span>
                    )}
                  </span>
                  <span className="shrink-0 font-display font-bold tabular-nums">
                    {format(def.id, e.value)}
                  </span>
                </div>
                <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-secondary">
                  {e.value !== null && (
                    <div
                      className={cn(
                        "h-full rounded-full",
                        shame
                          ? "bg-loss"
                          : i < 3 && !def.zoeira
                            ? "bg-primary"
                            : "bg-muted-foreground/50",
                      )}
                      style={{
                        width: `${barWidth(e.value, values, def.order)}%`,
                      }}
                    />
                  )}
                </div>
              </div>
            </li>
          );
        })}
      </ol>
    </section>
  );
}
