import type { GroupPlayer } from "@/lib/group";
import { PlayerAvatar } from "./player-avatar";
import { ViewOnLeetify } from "./view-on-leetify";

/** Estado de erro por card: um amigo indisponível não derruba a página. */
export function PlayerUnavailable({ player }: { player: GroupPlayer }) {
  return (
    <div className="flex items-center gap-3 rounded-xl border border-dashed border-border bg-card/50 p-4">
      <PlayerAvatar
        src={player.avatar}
        name={player.name}
        className="opacity-60"
      />
      <div className="min-w-0 flex-1">
        <p className="truncate font-medium">{player.name}</p>
        <p className="text-sm text-muted-foreground">
          {player.message ?? "Perfil indisponível no Leetify"}
        </p>
      </div>
      <ViewOnLeetify steam64Id={player.steam64_id} />
    </div>
  );
}
