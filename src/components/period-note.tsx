import { groupPeriod, type GroupPlayer } from "@/lib/group";

const day = (iso: string) => new Date(iso).toLocaleDateString("pt-BR");

/** Destaque do período dos dados: perfil (janela do Leetify) e histórico (/matches). */
export function PeriodNote({
  players,
  profile,
  history,
}: {
  players: GroupPlayer[];
  /** O que vem do /v3/profile nesta aba. */
  profile: string;
  /** O que é calculado do histórico (/matches) nesta aba. */
  history: string;
}) {
  const period = groupPeriod(players);
  const withHistory = players.filter((p) => p.history);
  return (
    <section className="rounded-xl border border-primary/30 bg-primary/5 p-4 text-sm">
      <h2 className="mb-2 text-xs font-semibold uppercase tracking-widest text-primary">
        Período dos dados
      </h2>
      <ul className="space-y-1 text-muted-foreground">
        <li>
          <strong className="text-foreground">{profile}:</strong> estatísticas
          do perfil do Leetify. A API não informa de quantas partidas é a média;
          ranks (Premier, Faceit, patentes) são os atuais.
        </li>
        {period && (
          <li>
            <strong className="text-foreground">{history}:</strong> últimas até{" "}
            {period.maxMatches} partidas de cada jogador, de{" "}
            <strong className="text-foreground">{day(period.from)}</strong> a{" "}
            <strong className="text-foreground">{day(period.to)}</strong>.
          </li>
        )}
      </ul>
      {withHistory.length > 0 && (
        <details className="mt-2 text-xs text-muted-foreground">
          <summary className="cursor-pointer">Período de cada jogador</summary>
          <ul className="mt-2 grid gap-x-4 gap-y-1 sm:grid-cols-2 lg:grid-cols-3">
            {withHistory.map((p) => (
              <li key={p.steam64_id} className="flex justify-between gap-2">
                <span className="truncate">{p.name}</span>
                <span className="shrink-0 tabular-nums">
                  {p.history!.matches} partidas · {day(p.history!.from)} a{" "}
                  {day(p.history!.to)}
                </span>
              </li>
            ))}
          </ul>
        </details>
      )}
    </section>
  );
}
