"use client";

import { useEffect, useState } from "react";

export function formatAgo(iso: string, now: number): string {
  const min = Math.max(0, Math.floor((now - Date.parse(iso)) / 60_000));
  if (min < 1) return "agora";
  if (min < 60) return `há ${min} min`;
  return `há ${Math.floor(min / 60)} h`;
}

/** Calculado no navegador: o HTML pode vir do cache e o "agora" do servidor envelhece. */
export function UpdatedAgo({ iso }: { iso: string }) {
  const [now, setNow] = useState<number | null>(null);
  useEffect(() => {
    const tick = () => setNow(Date.now());
    tick();
    const id = setInterval(tick, 60_000);
    return () => clearInterval(id);
  }, []);
  if (now === null) return null;
  return (
    <time dateTime={iso} title={new Date(iso).toLocaleString("pt-BR")}>
      Atualizado {formatAgo(iso, now)}
    </time>
  );
}
