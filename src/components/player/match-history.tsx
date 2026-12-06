"use client";

import { ChevronDown, TriangleAlert } from "lucide-react";
import { Fragment, useMemo, useState } from "react";
import { Button } from "@/components/ui/button";
import { fmt } from "@/lib/format";
import { matchTypeLabel, prettyMapName } from "@/lib/maps";
import type { MatchRow } from "@/lib/match";
import { cn } from "@/lib/utils";
import { describe } from "@/lib/metrics";
import { MapIcon } from "@/components/map-icon";

const PAGE_SIZE = 20;
const RESULT_LABEL = { win: "Vitória", loss: "Derrota", tie: "Empate" };
const RESULT_COLOR = {
  win: "text-win",
  loss: "text-loss",
  tie: "text-muted-foreground",
};

function Detail({
  label,
  children,
}: {
  label: string;
  children: React.ReactNode;
}) {
  return (
    <div>
      <dt className="text-[10px] uppercase tracking-wide text-muted-foreground">
        {label}
      </dt>
      <dd className="tabular-nums">{children}</dd>
    </div>
  );
}

/** Detalhes da partida. Precisão aqui é fração 0–1 (/matches), exibida como vem. */
function MatchDetails({ m }: { m: MatchRow }) {
  const s = m.stats;
  return (
    <dl className="grid grid-cols-2 gap-3 p-3 text-sm sm:grid-cols-3 lg:grid-cols-6">
      <Detail label="Multi-kills 1k–5k">
        {[s.multi1k, s.multi2k, s.multi3k, s.multi4k, s.multi5k].join(" / ")}
      </Detail>
      <Detail label="Precisão (accuracy)">{fmt(s.accuracy, 3)}</Detail>
      <Detail label="Precisão inimigo à vista">
        {fmt(s.accuracy_enemy_spotted, 3)}
      </Detail>
      <Detail label="Precisão na cabeça">{fmt(s.accuracy_head, 3)}</Detail>
      <Detail label="Precisão no spray">{fmt(s.spray_accuracy, 3)}</Detail>
      <Detail label="Flashes (jogadas/acertos/kills)">
        {s.flashbang_thrown} / {s.flashbang_hit_foe} /{" "}
        {s.flashbang_leading_to_kill}
      </Detail>
      <Detail label="HE / molotov / smoke">
        {s.he_thrown} / {s.molotov_thrown} / {s.smoke_thrown}
      </Detail>
      <Detail label="Trade kills (feitas/chances)">
        {s.trade_kills_succeed ?? "—"} / {s.trade_kill_opportunities ?? "—"}
      </Detail>
      <Detail label="Mortes trocadas (feitas/chances)">
        {s.traded_deaths_succeed ?? "—"} / {s.traded_death_opportunities ?? "—"}
      </Detail>
      <Detail label="Rating CT">{fmt(s.ct_leetify_rating, 4)}</Detail>
      <Detail label="Rating T">{fmt(s.t_leetify_rating, 4)}</Detail>
      <Detail label="Rounds">{s.rounds_count}</Detail>
    </dl>
  );
}

function Select({
  label,
  value,
  onChange,
  options,
}: {
  label: string;
  value: string;
  onChange: (v: string) => void;
  options: [string, string][];
}) {
  return (
    <label className="flex flex-col gap-1 text-xs text-muted-foreground">
      {label}
      <select
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className="rounded-md border border-input bg-secondary px-2 py-1.5 text-sm text-foreground"
      >
        <option value="">Todos</option>
        {options.map(([v, l]) => (
          <option key={v} value={v}>
            {l}
          </option>
        ))}
      </select>
    </label>
  );
}

export function MatchHistory({ matches }: { matches: MatchRow[] }) {
  const [map, setMap] = useState("");
  const [result, setResult] = useState("");
  const [type, setType] = useState("");
  const [page, setPage] = useState(0);
  const [open, setOpen] = useState<string | null>(null);

  const options = useMemo(() => {
    const uniq = (xs: string[]) => [...new Set(xs)];
    return {
      maps: uniq(matches.map((m) => m.map_name))
        .map((m): [string, string] => [m, prettyMapName(m)])
        .sort((a, b) => a[1].localeCompare(b[1])),
      types: uniq(matches.map((m) => m.data_source)).map(
        (d): [string, string] => [d, matchTypeLabel(d)],
      ),
    };
  }, [matches]);

  const filtered = matches.filter(
    (m) =>
      (!map || m.map_name === map) &&
      (!result || m.outcome === result) &&
      (!type || m.data_source === type),
  );
  const pages = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE));
  const current = Math.min(page, pages - 1);
  const rows = filtered.slice(current * PAGE_SIZE, (current + 1) * PAGE_SIZE);
  const filter = (set: (v: string) => void) => (v: string) => {
    set(v);
    setPage(0);
  };

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap gap-3">
        <Select
          label="Mapa"
          value={map}
          onChange={filter(setMap)}
          options={options.maps}
        />
        <Select
          label="Resultado"
          value={result}
          onChange={filter(setResult)}
          options={Object.entries(RESULT_LABEL)}
        />
        <Select
          label="Tipo"
          value={type}
          onChange={filter(setType)}
          options={options.types}
        />
      </div>

      <div className="overflow-x-auto">
        <table className="w-full min-w-[720px] text-left text-sm">
          <thead className="text-xs text-muted-foreground">
            <tr>
              <th className="py-2 font-normal">Data</th>
              <th className="py-2 font-normal">Mapa</th>
              <th className="py-2 font-normal">Placar</th>
              <th className="py-2 text-right font-normal">K / D / A</th>
              <th
                className="py-2 text-right font-normal"
                title={describe("dpr")}
              >
                ADR
              </th>
              <th
                className="py-2 text-right font-normal"
                title="total_hs_kills / total_kills"
              >
                HS% (kills)
              </th>
              <th
                className="py-2 text-right font-normal"
                title={describe("leetify_rating")}
              >
                Rating
              </th>
              <th className="py-2 text-right font-normal">MVPs</th>
              <th className="w-8" />
            </tr>
          </thead>
          <tbody>
            {rows.map((m) => {
              const s = m.stats;
              const isOpen = open === m.id;
              return (
                <Fragment key={m.id}>
                  <tr
                    className="cursor-pointer border-t border-border hover:bg-secondary/40"
                    onClick={() => setOpen(isOpen ? null : m.id)}
                  >
                    <td className="py-2 whitespace-nowrap text-muted-foreground">
                      {new Date(m.finished_at).toLocaleDateString("pt-BR")}
                    </td>
                    <td className="py-2">
                      <div className="flex items-center gap-1.5 whitespace-nowrap">
                        <MapIcon map={m.map_name} size={18} />
                        {prettyMapName(m.map_name)}
                        <span className="rounded bg-secondary px-1.5 py-0.5 text-[10px] text-muted-foreground">
                          {matchTypeLabel(m.data_source)}
                        </span>
                        {m.has_banned_player && (
                          <span
                            title="has_banned_player: partida com jogador banido"
                            className="inline-flex items-center gap-0.5 rounded bg-loss/20 px-1.5 py-0.5 text-[10px] text-loss"
                          >
                            <TriangleAlert className="size-3" /> banido
                          </span>
                        )}
                      </div>
                    </td>
                    <td
                      className={cn(
                        "py-2 font-semibold whitespace-nowrap tabular-nums",
                        m.outcome && RESULT_COLOR[m.outcome],
                      )}
                    >
                      {m.score ? `${m.score[0]}–${m.score[1]}` : "—"}
                      <span className="sr-only">
                        {m.outcome ? ` ${RESULT_LABEL[m.outcome]}` : ""}
                      </span>
                    </td>
                    <td className="py-2 text-right whitespace-nowrap tabular-nums">
                      {s.total_kills} / {s.total_deaths} / {s.total_assists}
                    </td>
                    <td className="py-2 text-right tabular-nums">
                      {fmt(s.dpr, 0)}
                    </td>
                    <td className="py-2 text-right tabular-nums">
                      {s.total_kills
                        ? `${fmt((s.total_hs_kills / s.total_kills) * 100, 0)}%`
                        : "—"}
                    </td>
                    <td
                      className={cn(
                        "py-2 text-right tabular-nums",
                        s.leetify_rating !== null &&
                          (s.leetify_rating >= 0 ? "text-win" : "text-loss"),
                      )}
                    >
                      {fmt(s.leetify_rating, 4)}
                    </td>
                    <td className="py-2 text-right tabular-nums">{s.mvps}</td>
                    <td className="py-2 text-right">
                      <button
                        type="button"
                        aria-expanded={isOpen}
                        aria-label="Detalhes da partida"
                        className="rounded p-1 text-muted-foreground hover:text-foreground"
                      >
                        <ChevronDown
                          className={cn(
                            "size-4 transition-transform",
                            isOpen && "rotate-180",
                          )}
                        />
                      </button>
                    </td>
                  </tr>
                  {isOpen && (
                    <tr className="bg-secondary/30">
                      <td colSpan={9}>
                        <MatchDetails m={m} />
                      </td>
                    </tr>
                  )}
                </Fragment>
              );
            })}
          </tbody>
        </table>
        {rows.length === 0 && (
          <p className="py-6 text-center text-sm text-muted-foreground">
            Nenhuma partida com esses filtros.
          </p>
        )}
      </div>

      <div className="flex items-center justify-between text-sm text-muted-foreground">
        <span>
          {filtered.length} partidas · página {current + 1} de {pages}
        </span>
        <div className="flex gap-2">
          <Button
            variant="outline"
            size="sm"
            disabled={current === 0}
            onClick={() => setPage(current - 1)}
          >
            Anterior
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={current >= pages - 1}
            onClick={() => setPage(current + 1)}
          >
            Próxima
          </Button>
        </div>
      </div>
    </div>
  );
}
