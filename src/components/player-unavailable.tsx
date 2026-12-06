import type { GroupPlayer } from "@/lib/group";
import { cn } from "@/lib/utils";
import { PlayerAvatar } from "./player-avatar";
import { ViewOnLeetify } from "./view-on-leetify";

export const UNAVAILABLE_REASON: Record<
  GroupPlayer["status"],
  { label: string; className: string }
> = {
  ok: { label: "", className: "" },
  private: {
    label: "Perfil privado",
    className: "bg-amber-500/15 text-amber-300",
  },
  not_found: {
    label: "Sem conta no Leetify",
    className: "bg-sky-500/15 text-sky-300",
  },
  error: { label: "Erro temporário", className: "bg-loss/15 text-loss" },
};

/** Estado de erro por card: um amigo indisponível não derruba a página. */
export function PlayerUnavailable({ player }: { player: GroupPlayer }) {
  const reason = UNAVAILABLE_REASON[player.status];
  return (
    <div className="flex items-center gap-3 rounded-xl border border-dashed border-border bg-card/50 p-4">
      <PlayerAvatar
        src={player.avatar}
        name={player.name}
        className="opacity-60"
      />
      <div className="min-w-0 flex-1">
        <p className="flex flex-wrap items-center gap-2 font-medium">
          <span className="truncate">{player.name}</span>
          {reason.label && (
            <span
              className={cn(
                "rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-wide",
                reason.className,
              )}
            >
              {reason.label}
            </span>
          )}
        </p>
        <p className="text-sm text-muted-foreground">
          {player.message ?? "Perfil indisponível no Leetify"}
        </p>
      </div>
      <ViewOnLeetify steam64Id={player.steam64_id} />
    </div>
  );
}
