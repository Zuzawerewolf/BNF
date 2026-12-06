import type { Metadata } from "next";
import { PeriodNote } from "@/components/period-note";
import { PlayerAvatar } from "@/components/player-avatar";
import { UNAVAILABLE_REASON } from "@/components/player-unavailable";
import { RankingCard } from "@/components/ranking-card";
import { ViewOnLeetify } from "@/components/view-on-leetify";
import { fmt } from "@/lib/format";
import { getGroupData, type GroupPlayer } from "@/lib/group";
import { describe } from "@/lib/metrics";

export const metadata: Metadata = { title: "Ranks" };

function FlashKing({ player }: { player: GroupPlayer }) {
  const s = player.profile!.stats;
  const perRound = player.flashesPerRound;
  const nums = [
    {
      label: "flashes por partida",
      value: fmt(s.flashbang_thrown, 2),
      field: "stats.flashbang_thrown",
    },
    {
      label: "inimigos cegos por flash",
      value: fmt(s.flashbang_hit_foe_per_flashbang, 2),
      field: "stats.flashbang_hit_foe_per_flashbang",
    },
    {
      label: "flashes que viraram kill",
      value: fmt(s.flashbang_leading_to_kill, 2),
      field: "stats.flashbang_leading_to_kill",
    },
  ];
  return (
    <section className="rounded-xl bg-gradient-to-br from-primary/20 to-card p-5 ring-1 ring-primary/40">
      <div className="flex flex-wrap items-center gap-4">
        <PlayerAvatar src={player.avatar} name={player.name} size={64} />
        <div className="min-w-0 flex-1">
          <p className="text-xs uppercase tracking-widest text-primary">
            Rei da Flash
          </p>
          <h2 className="truncate font-display text-3xl font-bold">
            {player.name}
          </h2>
        </div>
        <ViewOnLeetify steam64Id={player.steam64_id} />
      </div>
      <dl className="mt-4 grid grid-cols-3 gap-3">
        {nums.map((n) => (
          <div key={n.field} title={describe(n.field)}>
            <dd className="font-display text-2xl font-bold tabular-nums">
              {n.value}
            </dd>
            <dt className="text-xs text-muted-foreground">{n.label}</dt>
          </div>
        ))}
      </dl>
      {perRound && (
        <p className="mt-4 border-t border-border pt-3 text-sm text-muted-foreground">
          <span className="font-display text-lg font-bold text-foreground tabular-nums">
            {fmt(perRound.value, 2)}
          </span>{" "}
          flashes por round, calculado das últimas {perRound.matches} partidas
          (Σ flashbang_thrown / Σ rounds_count). Número nosso, não substitui o
          do Leetify.
        </p>
      )}
    </section>
  );
}

export default async function RanksPage() {
  const { players, rankings } = await getGroupData();
  const byId = new Map(players.map((p) => [p.steam64_id, p]));
  const kingId = rankings.find((r) => r.def.id === "flash_thrown")?.entries[0]
    ?.id;
  const king = kingId ? byId.get(kingId) : undefined;
  const unavailable = players.filter((p) => !p.profile);

  return (
    <div className="space-y-6">
      <PeriodNote
        players={players}
        profile="Rankings"
        history="Flashes por round"
      />
      {king?.profile && <FlashKing player={king} />}
      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
        {rankings.map((r) => (
          <RankingCard key={r.def.id} ranking={r} players={byId} />
        ))}
      </div>
      {unavailable.length > 0 && (
        <p className="text-sm text-muted-foreground">
          Fora dos rankings:{" "}
          {unavailable
            .map((p) => `${p.name} (${UNAVAILABLE_REASON[p.status].label})`)
            .join(", ")}
        </p>
      )}
    </div>
  );
}
