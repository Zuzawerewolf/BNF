import { ArrowDown, ArrowUp, TriangleAlert } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { Breakdown, GroupScore } from "@/components/group-score";
import { FormChart, type FormPoint } from "@/components/player/form-chart";
import { MatchHistory } from "@/components/player/match-history";
import { RatingRadar } from "@/components/player/rating-radar";
import { PlayerAvatar } from "@/components/player-avatar";
import { PlayerUnavailable } from "@/components/player-unavailable";
import {
  FaceitBadge,
  PremierBadge,
  SkillGroupBadge,
  ValueBadge,
} from "@/components/rank-badge";
import { ViewOnLeetify } from "@/components/view-on-leetify";
import { STAT_GROUPS, type StatItem } from "@/config/player-stats";
import { fmt, fmtInt, fmtWinrate } from "@/lib/format";
import { getFriends } from "@/lib/friends";
import type { GroupPlayer } from "@/lib/group";
import { prettyMapName } from "@/lib/maps";
import { movingAverage } from "@/lib/match";
import { getPlayerData, groupAverage } from "@/lib/player";
import { cn } from "@/lib/utils";

type Props = PageProps<"/player/[steam64_id]">;

// Só IDs do friends.json: qualquer outro vira 404 de verdade, antes de renderizar
export const dynamicParams = false;
export async function generateStaticParams() {
  return (await getFriends()).map((f) => ({ steam64_id: f.steam64_id }));
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const data = await getPlayerData((await params).steam64_id);
  return { title: data?.player.name ?? "Jogador" };
}

function Section({
  title,
  hint,
  children,
}: {
  title: string;
  hint?: string;
  children: React.ReactNode;
}) {
  return (
    <section className="rounded-xl bg-card p-4 ring-1 ring-border sm:p-5">
      <h2 className="font-semibold">{title}</h2>
      {hint && <p className="text-[11px] text-muted-foreground">{hint}</p>}
      <div className="mt-3">{children}</div>
    </section>
  );
}

function StatRow({
  item,
  value,
  avg,
}: {
  item: StatItem;
  value: number;
  avg: number | null;
}) {
  const diff = avg === null ? 0 : value - avg;
  const good = item.better === "higher" ? diff > 0 : diff < 0;
  return (
    <div
      className="flex items-center justify-between gap-2 border-t border-border py-1.5 text-sm first:border-0"
      title={`stats.${item.key}`}
    >
      <span className="text-muted-foreground">{item.label}</span>
      <span className="flex items-center gap-1 font-display font-bold tabular-nums">
        {fmt(value, 2)}
        {avg !== null && Math.abs(diff) > 1e-9 && (
          <span
            className={cn("inline-flex", good ? "text-win" : "text-loss")}
            title={`Média do grupo: ${fmt(avg, 2)}`}
          >
            {diff > 0 ? (
              <ArrowUp
                className="size-3.5"
                aria-label="acima da média do grupo"
              />
            ) : (
              <ArrowDown
                className="size-3.5"
                aria-label="abaixo da média do grupo"
              />
            )}
          </span>
        )}
      </span>
    </div>
  );
}

function Header({ player, total }: { player: GroupPlayer; total: number }) {
  const p = player.profile;
  return (
    <section className="flex flex-col gap-5 rounded-xl bg-card p-5 ring-1 ring-border md:flex-row">
      <div className="flex flex-1 items-start gap-4">
        <PlayerAvatar src={player.avatar} name={player.name} size={96} />
        <div className="min-w-0 space-y-2">
          <h1 className="font-display text-4xl font-bold leading-none">
            {player.name}
          </h1>
          {player.position && (
            <p className="text-sm text-muted-foreground">
              #{player.position} de {total} no grupo
            </p>
          )}
          <div className="flex flex-wrap gap-x-4 gap-y-1 text-sm">
            <ViewOnLeetify steam64Id={player.steam64_id} />
            <a
              href={player.steamUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="font-medium text-muted-foreground hover:text-foreground hover:underline"
            >
              Perfil Steam
            </a>
          </div>
          {p && (
            <dl className="flex flex-wrap gap-x-5 gap-y-1 pt-1 text-sm">
              <div>
                <dt className="text-[10px] uppercase text-muted-foreground">
                  Partidas
                </dt>
                <dd className="font-display text-lg font-bold">
                  {fmtInt(p.total_matches)}
                </dd>
              </div>
              <div>
                <dt className="text-[10px] uppercase text-muted-foreground">
                  Winrate
                </dt>
                <dd className="font-display text-lg font-bold">
                  {fmtWinrate(p.winrate)}
                </dd>
              </div>
              {p.first_match_date && (
                <div>
                  <dt className="text-[10px] uppercase text-muted-foreground">
                    1ª partida
                  </dt>
                  <dd className="font-display text-lg font-bold">
                    {new Date(p.first_match_date).toLocaleDateString("pt-BR")}
                  </dd>
                </div>
              )}
            </dl>
          )}
          {p && p.bans.length > 0 && (
            <p className="inline-flex items-center gap-1.5 rounded-md bg-loss/15 px-2 py-1 text-sm text-loss">
              <TriangleAlert className="size-4" />
              Este perfil tem {p.bans.length} banimento(s) registrado(s) no
              Leetify.
            </p>
          )}
        </div>
      </div>
      {player.score && player.score.score !== null && (
        <div className="space-y-3 md:w-96">
          <GroupScore score={player.score} playerName={player.name} size="lg" />
          <Breakdown score={player.score} />
        </div>
      )}
    </section>
  );
}

export default async function PlayerPage({ params }: Props) {
  const data = await getPlayerData((await params).steam64_id);
  if (!data) notFound();
  const { player, group, matches } = data;
  const p = player.profile;
  const available = group.players.filter((x) => x.profile);

  if (!p) {
    return (
      <div className="space-y-6">
        <Header player={player} total={available.length} />
        <PlayerUnavailable player={player} />
      </div>
    );
  }

  const radar = (["aim", "positioning", "utility"] as const).map((k) => ({
    label: k[0].toUpperCase() + k.slice(1),
    field: `rating.${k}`,
    player: p.rating[k],
    group: groupAverage(available, (x) => x.rating[k]),
  }));

  const chrono = matches ? [...matches].reverse() : [];
  const avg5 = movingAverage(chrono.map((m) => m.stats.leetify_rating));
  const form: FormPoint[] = chrono.map((m, i) => ({
    date: new Date(m.finished_at).toLocaleDateString("pt-BR", {
      day: "2-digit",
      month: "2-digit",
    }),
    map: prettyMapName(m.map_name),
    rating: m.stats.leetify_rating,
    avg5: avg5[i],
    outcome: m.outcome,
  }));

  const byId = new Map(group.players.map((x) => [x.steam64_id, x]));
  const duos = p.teammates.flatMap((t) => {
    const mate = byId.get(t.steam64_id);
    return mate ? [{ mate, count: t.recent_matches_count }] : [];
  });

  return (
    <div className="space-y-6">
      <Header player={player} total={available.length} />

      <Section title="Ranks">
        <div className="flex flex-wrap gap-2">
          <ValueBadge
            size="lg"
            label="Leetify"
            value={p.ranks.leetify}
            field="ranks.leetify"
          />
          <PremierBadge size="lg" rating={p.ranks.premier} />
          <FaceitBadge
            size="lg"
            level={p.ranks.faceit}
            elo={p.ranks.faceit_elo}
          />
          <SkillGroupBadge size="lg" label="Wingman" rank={p.ranks.wingman} />
          <ValueBadge
            size="lg"
            label="Renown"
            value={p.ranks.renown}
            field="ranks.renown"
          />
        </div>
        {p.ranks.competitive.length > 0 && (
          <>
            <h3 className="mt-5 mb-2 text-sm text-muted-foreground">
              Competitivo por mapa{" "}
              <span className="font-mono text-[11px]">ranks.competitive</span>
            </h3>
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-4 lg:grid-cols-7">
              {[...p.ranks.competitive]
                .sort((a, b) => b.rank - a.rank)
                .map((c) => (
                  <SkillGroupBadge
                    key={c.map_name}
                    label={prettyMapName(c.map_name)}
                    rank={c.rank}
                  />
                ))}
            </div>
          </>
        )}
      </Section>

      <Section
        title="Rating Leetify"
        hint="rating.aim, rating.positioning e rating.utility na escala 0–100 do Leetify, contra a média do grupo"
      >
        <div className="grid gap-4 lg:grid-cols-[1fr_auto]">
          <RatingRadar data={radar} playerName={player.name} />
          <dl className="grid grid-cols-2 gap-2 self-center lg:w-64">
            {(["clutch", "opening", "ct_leetify", "t_leetify"] as const).map(
              (k) => (
                <div
                  key={k}
                  className="rounded-lg bg-secondary p-3"
                  title={`rating.${k}`}
                >
                  <dt className="text-[10px] uppercase tracking-wide text-muted-foreground">
                    {k}
                  </dt>
                  <dd className="font-display text-xl font-bold tabular-nums">
                    {fmt(p.rating[k], 4)}
                  </dd>
                </div>
              ),
            )}
          </dl>
        </div>
      </Section>

      <div className="grid gap-4 md:grid-cols-2">
        {STAT_GROUPS.map((g) => (
          <Section
            key={g.title}
            title={g.title}
            hint="↑/↓ comparado com a média do grupo"
          >
            {g.items.map((item) => (
              <StatRow
                key={item.key}
                item={item}
                value={p.stats[item.key]}
                avg={groupAverage(available, (x) => x.stats[item.key])}
              />
            ))}
          </Section>
        ))}
      </div>

      {matches && matches.length > 0 && (
        <>
          <Section
            title="Forma recente"
            hint={`leetify_rating das últimas ${matches.length} partidas (/matches), em ordem cronológica. Pontos: verde vitória, vermelho derrota. Linha azul: média móvel de 5.`}
          >
            <FormChart data={form} />
          </Section>

          <Section
            title="Histórico de partidas"
            hint="Do /matches, só os stats deste jogador. Clique numa partida para ver os detalhes. Precisão aqui é fração 0–1, como vem da API."
          >
            <MatchHistory matches={matches} />
          </Section>
        </>
      )}
      {!matches && (
        <p className="text-sm text-muted-foreground">
          Histórico de partidas indisponível no Leetify agora.
        </p>
      )}

      {duos.length > 0 && (
        <Section
          title="Duplas no grupo"
          hint="recent_teammates: partidas recentes jogadas juntos"
        >
          <ul className="flex flex-wrap gap-3">
            {duos.map(({ mate, count }) => (
              <li key={mate.steam64_id}>
                <Link
                  href={`/player/${mate.steam64_id}`}
                  className="flex items-center gap-2 rounded-lg bg-secondary px-3 py-2 hover:ring-1 hover:ring-primary/50"
                >
                  <PlayerAvatar src={mate.avatar} name={mate.name} size={28} />
                  <span>{mate.name}</span>
                  <span className="font-display font-bold text-primary">
                    {count}
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        </Section>
      )}
    </div>
  );
}
