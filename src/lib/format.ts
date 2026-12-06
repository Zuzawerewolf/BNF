// Formatação de exibição. Só arredonda casas decimais: nenhum valor do Leetify é reescalado.

/** Valor do Leetify com ponto decimal, como no site deles (1.43, 73.9). */
export function fmt(v: number | null | undefined, digits = 1): string {
  return v === null || v === undefined || !Number.isFinite(v)
    ? "—"
    : String(Number(v.toFixed(digits)));
}

/** winrate vem como fração (0.5357); exibido como porcentagem, igual ao site do Leetify. */
export function fmtWinrate(v: number | null | undefined): string {
  return v === null || v === undefined ? "—" : `${fmt(v * 100, 1)}%`;
}

export function fmtInt(v: number | null | undefined): string {
  return v === null || v === undefined
    ? "—"
    : Math.round(v).toLocaleString("pt-BR");
}
