import { PeriodNote } from "@/components/period-note";
import type { Metadata } from "next";
import Link from "next/link";
import { PlayerAvatar } from "@/components/player-avatar";
import { SKILL_COLORS } from "@/components/rank-badge";
import { fmt, fmtWinrate } from "@/lib/format";
import { getGroupData, type GroupPlayer, type MapStat } from "@/lib/group";
import { groupMapTotals, prettyMapName, type GroupMapTotal } from "@/lib/maps";
import { skillGroupName, skillGroupTier } from "@/lib/ranks";
import { cn } from "@/lib/utils";
import { MapIcon } from "@/components/map-icon";

export const metadata: Metadata = { title: "Mapas" };

/** Matriz jogador × mapa com o rank competitivo de ranks.competitive. */
function Heatmap({ players }: { players: GroupPlayer[] }) {
  const maps = [
    ...new Set(
      players.flatMap((p) =>
        p.profile!.ranks.competitive.map((c) => c.map_name),
      ),
    ),
  ].sort((a, b) => prettyMapName(a).localeCompare(prettyMapName(b)));
  if (maps.length === 0) return null;
  return (
    <section className="rounded-xl bg-card p-4 ring-1 ring-border">
      <h2 className="font-semibold">Rank competitivo por mapa</h2>
      <p className="mb-3 font-mono text-[11px] text-muted-foreground">
        ranks.competitive · skill group 1–18
      </p>
      <div className="overflow-x-auto">
        <table className="w-full border-separate border-spacing-1 text-xs">
          <thead>
            <tr>
              <th className="sticky left-0 bg-card" />
              {maps.map((m) => (
                <th
                  key={m}
                  scope="col"
                  className="px-1 pb-1 font-normal whitespace-nowrap text-muted-foreground"
                >
                  <span className="inline-flex flex-col items-center gap-1">
                    <MapIcon map={m} size={20} />
                    {prettyMapName(m)}
                  </span>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {players.map((p) => {
              const ranks = new Map(
                p.profile!.ranks.competitive.map((c) => [c.map_name, c.rank]),
              );
              return (
                <tr key={p.steam64_id}>
                  <th
                    scope="row"
                    className="sticky left-0 bg-card pr-2 text-left font-medium whitespace-nowrap"
                  >
                    {p.name}
                  </th>
                  {maps.map((m) => {
                    const rank = ranks.get(m) ?? 0;
                    return (
                      <td
                        key={m}
                        title={`${p.name} · ${prettyMapName(m)}: ${skillGroupName(rank)}`}
                        className={cn(
                          "h-9 min-w-12 rounded text-center font-display text-sm font-bold",
                          rank
                            ? SKILL_COLORS[skillGroupTier(rank)]
                            : "bg-secondary/40",
                        )}
                      >
                        {rank || ""}
                      </td>
                    );
                  })}
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </section>
  );
}

function MapHighlight({
  title,
  total,
  tone,
}: {
  title: string;
  total: GroupMapTotal | undefined;
  tone: "win" | "loss";
}) {
  if (!total) return null;
  return (
    <div className="rounded-xl bg-card p-4 ring-1 ring-border">
      <p className="text-[11px] uppercase tracking-wide text-muted-foreground">
        {title}
      </p>
      <p className="flex items-center gap-2 font-display text-3xl font-bold">
        <MapIcon map={total.map} size={32} />
        {prettyMapName(total.map)}
      </p>
      <p className="text-sm text-muted-foreground">
        <span
          className={cn(
            "font-semibold",
            tone === "win" ? "text-win" : "text-loss",
          )}
        >
          {fmtWinrate(total.winrate)}
        </span>{" "}
        de vitórias em {total.matches} partidas do grupo
      </p>
    </div>
  );
}

type Row = { player: GroupPlayer; stat: MapStat };

/** Ranking do mapa: média de leetify_rating (maior primeiro), depois winrate. */
function sortRows(a: Row, b: Row) {
  const ra = a.stat.avgLeetifyRating;
  const rb = b.stat.avgLeetifyRating;
  if (ra !== rb) {
    if (ra === null) return 1;
    if (rb === null) return -1;
    return rb - ra;
  }
  return b.stat.wins / b.stat.matches - a.stat.wins / a.stat.matches;
}

export default async function MapasPage({ searchParams }: PageProps<"/mapas">) {
  const { mapa } = await searchParams;
  const { players } = await getGroupData();
  const ok = players.filter((p) => p.profile);
  const totals = groupMapTotals(ok.map((p) => p.maps));
  const played = groupMapTotals(
    ok.map((p) => p.maps),
    1,
  ).sort((a, b) => b.matches - a.matches || a.map.localeCompare(b.map));
  const selected =
    typeof mapa === "string" && played.some((m) => m.map === mapa)
      ? mapa
      : played[0]?.map;
  const rows: Row[] = ok
    .flatMap((player) => {
      const stat = player.maps.find((m) => m.map === selected);
      return stat ? [{ player, stat }] : [];
    })
    .sort(sortRows);
  const missing = ok.filter((p) => !rows.some((r) => r.player === p));

  return (
    <div className="space-y-6">
      <PeriodNote
        players={ok}
        profile="Rank por mapa"
        history="Melhor/pior mapa e desempenho por mapa"
      />
      {totals.length > 0 && (
        <div className="grid gap-3 sm:grid-cols-2">
          <MapHighlight
            title="Melhor mapa do grupo"
            total={totals[0]}
            tone="win"
          />
          {totals.length > 1 && (
            <MapHighlight
              title="Mapa maldito"
              total={totals.at(-1)}
              tone="loss"
            />
          )}
        </div>
      )}
      {totals.length > 0 && (
        <p className="-mt-3 text-xs text-muted-foreground">
          Winrate somando as últimas partidas de todos (/matches), mínimo de 3
          partidas no mapa. Número nosso, não do Leetify.
        </p>
      )}

      {ok.length > 0 && <Heatmap players={ok} />}

      {selected && (
        <section className="rounded-xl bg-card p-4 ring-1 ring-border">
          <h2 className="font-semibold">Desempenho por mapa</h2>
          <p className="mb-3 text-[11px] text-muted-foreground">
            Das últimas partidas de cada amigo (/matches). Média de
            leetify_rating e de kd_ratio por partida, como vêm do Leetify.
          </p>
          <nav
            aria-label="Escolher mapa"
            className="mb-4 flex flex-wrap gap-1.5"
          >
            {played.map((m) => (
              <Link
                key={m.map}
                href={`/mapas?mapa=${encodeURIComponent(m.map)}`}
                scroll={false}
                aria-current={m.map === selected ? "page" : undefined}
                className={cn(
                  "inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-sm transition-colors",
                  m.map === selected
                    ? "bg-primary text-primary-foreground"
                    : "bg-secondary text-muted-foreground hover:text-foreground",
                )}
              >
                <MapIcon map={m.map} />
                {prettyMapName(m.map)}
                <span className="opacity-70">{m.matches}</span>
              </Link>
            ))}
          </nav>

          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="text-xs text-muted-foreground">
                <tr>
                  <th className="py-2 pr-2 font-normal">#</th>
                  <th className="py-2 pr-2 font-normal">Jogador</th>
                  <th className="py-2 pr-2 text-right font-normal">Partidas</th>
                  <th className="py-2 pr-2 text-right font-normal">Winrate</th>
                  <th
                    className="py-2 pr-2 text-right font-normal"
                    title="média de leetify_rating"
                  >
                    Leetify rating
                  </th>
                  <th
                    className="py-2 text-right font-normal"
                    title="média de kd_ratio"
                  >
                    K/D
                  </th>
                </tr>
              </thead>
              <tbody>
                {rows.map(({ player, stat }, i) => (
                  <tr
                    key={player.steam64_id}
                    className="border-t border-border"
                  >
                    <td className="py-2 pr-2 font-display font-bold text-muted-foreground">
                      {i + 1}
                    </td>
                    <td className="py-2 pr-2">
                      <Link
                        href={`/player/${player.steam64_id}`}
                        className="flex items-center gap-2 hover:underline"
                      >
                        <PlayerAvatar
                          src={player.avatar}
                          name={player.name}
                          size={24}
                        />
                        <span className="truncate">{player.name}</span>
                      </Link>
                    </td>
                    <td className="py-2 pr-2 text-right tabular-nums">
                      {stat.matches}
                    </td>
                    <td
                      className={cn(
                        "py-2 pr-2 text-right tabular-nums",
                        stat.wins / stat.matches >= 0.5
                          ? "text-win"
                          : "text-loss",
                      )}
                    >
                      {fmtWinrate(stat.wins / stat.matches)}
                    </td>
                    <td className="py-2 pr-2 text-right tabular-nums">
                      {fmt(stat.avgLeetifyRating, 4)}
                    </td>
                    <td className="py-2 text-right tabular-nums">
                      {fmt(stat.avgKd, 2)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {missing.length > 0 && (
            <p className="mt-3 text-xs text-muted-foreground">
              Sem partidas recentes em {prettyMapName(selected)}:{" "}
              {missing.map((p) => p.name).join(", ")}
            </p>
          )}
        </section>
      )}

      {ok.length === 0 && (
        <p className="text-muted-foreground">
          Nenhum perfil disponível no Leetify agora.
        </p>
      )}
    </div>
  );
}
