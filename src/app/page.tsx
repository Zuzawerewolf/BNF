import { PlayerAvatar } from "@/components/player-avatar";
import { PlayerCard } from "@/components/player-card";
import { PlayerUnavailable } from "@/components/player-unavailable";
import { SCORE_NAME } from "@/config/score";
import { fmt, fmtInt } from "@/lib/format";
import { getGroupData, type GroupPlayer } from "@/lib/group";

function Highlight({
  title,
  player,
  value,
  hint,
}: {
  title: string;
  player: GroupPlayer | undefined;
  value: string;
  hint: string;
}) {
  if (!player) return null;
  return (
    <div className="flex items-center gap-3 rounded-xl bg-card p-4 ring-1 ring-border">
      <PlayerAvatar src={player.avatar} name={player.name} size={40} />
      <div className="min-w-0 flex-1">
        <p className="text-[11px] uppercase tracking-wide text-muted-foreground">
          {title}
        </p>
        <p className="truncate font-semibold">{player.name}</p>
      </div>
      <div className="text-right">
        <p className="font-display text-2xl font-bold text-primary tabular-nums">
          {value}
        </p>
        <p className="text-[10px] text-muted-foreground">{hint}</p>
      </div>
    </div>
  );
}

export default async function Home() {
  const { players, rankings } = await getGroupData();
  const ok = players.filter((p) => p.profile);
  const byId = new Map(players.map((p) => [p.steam64_id, p]));
  const top = (id: string) => rankings.find((r) => r.def.id === id)?.entries[0];
  const flash = top("flash_thrown");
  const mostMatches = ok.reduce<GroupPlayer | undefined>(
    (best, p) =>
      !best || p.profile!.total_matches > best.profile!.total_matches
        ? p
        : best,
    undefined,
  );

  return (
    <div className="space-y-6">
      {ok.length > 0 && (
        <section
          aria-label="Destaques do grupo"
          className="grid gap-3 md:grid-cols-3"
        >
          <Highlight
            title={`Melhor ${SCORE_NAME}`}
            player={ok[0]}
            value={fmt(ok[0].score?.score)}
            hint="métrica própria"
          />
          <Highlight
            title="Rei da Flash"
            player={flash && byId.get(flash.id)}
            value={fmt(flash?.value, 2)}
            hint="stats.flashbang_thrown"
          />
          <Highlight
            title="Mais partidas"
            player={mostMatches}
            value={fmtInt(mostMatches?.profile?.total_matches)}
            hint="total_matches"
          />
        </section>
      )}

      <section
        aria-label="Jogadores"
        className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4"
      >
        {players.map((p) =>
          p.profile ? (
            <PlayerCard key={p.steam64_id} player={p} />
          ) : (
            <PlayerUnavailable key={p.steam64_id} player={p} />
          ),
        )}
      </section>
    </div>
  );
}
