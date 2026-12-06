"use client";

import { Info } from "lucide-react";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { LOW_DATA_MATCHES, SCORE_COMPONENTS, SCORE_NAME } from "@/config/score";
import type { PlayerScore } from "@/lib/score";
import { cn } from "@/lib/utils";

const pct = (w: number) => `${Math.round(w * 1000) / 10}%`;
const BAR_COLORS = [
  "bg-chart-1",
  "bg-chart-2",
  "bg-chart-3",
  "bg-chart-4",
  "bg-chart-5",
  "bg-sky-300",
  "bg-pink-400",
  "bg-lime-300",
];

/** Decomposição da nota de um jogador: barra empilhada + valor bruto do Leetify. */
export function Breakdown({ score }: { score: PlayerScore }) {
  return (
    <div className="space-y-3">
      <div
        className="flex h-3 overflow-hidden rounded-full bg-secondary"
        aria-hidden
      >
        {score.components.map((c, i) => (
          <div
            key={c.id}
            className={BAR_COLORS[i % BAR_COLORS.length]}
            style={{ width: `${c.contribution}%` }}
          />
        ))}
      </div>
      <table className="w-full text-left text-xs">
        <thead className="text-muted-foreground">
          <tr>
            <th className="py-1 font-normal">Componente</th>
            <th className="py-1 font-normal">Valor no Leetify</th>
            <th className="py-1 text-right font-normal">No grupo</th>
            <th className="py-1 text-right font-normal">Pontos</th>
          </tr>
        </thead>
        <tbody>
          {score.components.map((c, i) => {
            const def = SCORE_COMPONENTS.find((d) => d.id === c.id);
            return (
              <tr key={c.id} className="border-t border-border">
                <td className="py-1">
                  <span
                    className={cn(
                      "mr-1.5 inline-block size-2 rounded-full",
                      BAR_COLORS[i % BAR_COLORS.length],
                    )}
                  />
                  {def?.label ?? c.id}
                </td>
                <td className="py-1 tabular-nums">{c.raw ?? "—"}</td>
                <td className="py-1 text-right tabular-nums">
                  {c.normalized === null ? "—" : c.normalized.toFixed(0)}
                </td>
                <td className="py-1 text-right tabular-nums">
                  {c.contribution.toFixed(1)}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

/** Tela "Como a nota é calculada" (seção 6.3); lê de src/config/score.ts. */
export function ScoreInfo({
  score,
  playerName,
}: {
  score?: PlayerScore | null;
  playerName?: string;
}) {
  return (
    <Dialog>
      <DialogTrigger
        aria-label="Como a nota é calculada"
        className="relative z-10 inline-flex size-5 items-center justify-center rounded-full text-muted-foreground hover:text-foreground"
      >
        <Info className="size-4" />
      </DialogTrigger>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Como a {SCORE_NAME} é calculada</DialogTitle>
          <DialogDescription>
            Métrica própria do BNF, <strong>não é do Leetify</strong>. Os
            valores do Leetify são mostrados como vêm da API; a nota só os
            compara dentro do grupo.
          </DialogDescription>
        </DialogHeader>

        {score && score.score !== null && (
          <section className="space-y-2">
            <h3 className="font-medium">
              {playerName ? `Nota de ${playerName}` : "Decomposição"}:{" "}
              <span className="font-display text-lg text-primary">
                {score.score}
              </span>
            </h3>
            <Breakdown score={score} />
          </section>
        )}

        <table className="w-full text-left text-xs">
          <thead className="text-muted-foreground">
            <tr>
              <th className="py-1 font-normal">Componente</th>
              <th className="py-1 font-normal">Campo do Leetify</th>
              <th className="py-1 text-right font-normal">Peso</th>
              <th className="py-1 text-right font-normal">Melhor quando</th>
            </tr>
          </thead>
          <tbody>
            {SCORE_COMPONENTS.map((c) => (
              <tr key={c.id} className="border-t border-border">
                <td className="py-1">{c.label}</td>
                <td className="py-1 font-mono">{c.field}</td>
                <td className="py-1 text-right tabular-nums">
                  {pct(c.weight)}
                </td>
                <td className="py-1 text-right">
                  {c.better === "higher" ? "maior" : "menor"}
                </td>
              </tr>
            ))}
          </tbody>
        </table>

        <ol className="list-decimal space-y-1 pl-5 text-sm text-muted-foreground">
          <li>Pegamos o valor de cada componente direto do Leetify.</li>
          <li>
            Dentro do grupo, o melhor valor vira 100 e o pior vira 0; os outros
            ficam proporcionais no meio. Se todos empatam (ou só há 1 jogador),
            todos recebem 50.
          </li>
          <li>
            Se um componente não existe para alguém (ex.: sem Leetify Rating), o
            peso dele é dividido entre os outros componentes dessa pessoa.
          </li>
          <li>
            A nota é a média ponderada desses valores, de 0 a 100, com 1 casa
            decimal.
          </li>
          <li>
            Quem tem menos de {LOW_DATA_MATCHES} partidas recebe o selo
            &quot;poucos dados&quot;.
          </li>
        </ol>
        <p className="text-sm">
          <strong>A nota é relativa ao grupo:</strong> se um amigo novo entra, a
          nota dos outros pode mudar.
        </p>
      </DialogContent>
    </Dialog>
  );
}

/** Nota do Grupo em destaque, com ⓘ e selos. */
export function GroupScore({
  score,
  playerName,
  size = "md",
}: {
  score: PlayerScore | null;
  playerName?: string;
  size?: "md" | "lg";
}) {
  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-center gap-1 text-[11px] uppercase tracking-wide text-muted-foreground">
        {SCORE_NAME}
        <ScoreInfo score={score} playerName={playerName} />
      </div>
      <div className="flex items-baseline gap-2">
        <span
          className={cn(
            "font-display font-bold tabular-nums text-primary",
            size === "lg" ? "text-5xl" : "text-3xl",
          )}
        >
          {score?.score ?? "—"}
        </span>
        <span className="text-[10px] text-muted-foreground">
          métrica própria, não é do Leetify
        </span>
      </div>
      {score?.lowData && (
        <span className="w-fit rounded bg-secondary px-1.5 py-0.5 text-[10px] text-muted-foreground">
          poucos dados
        </span>
      )}
    </div>
  );
}
