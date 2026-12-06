import { cache } from "react";
import { getGroupData, type GroupData, type GroupPlayer } from "./group";
import { getMatches, getProfile } from "./leetify";
import { toMatchRows, type MatchRow } from "./match";

export type PlayerData = {
  player: GroupPlayer;
  group: GroupData;
  /** Do /matches, só os stats deste ID, mais nova primeiro. null = histórico indisponível. */
  matches: MatchRow[] | null;
};

/** Média simples do grupo (só jogadores disponíveis); referência das setas ↑/↓ e do radar. */
export function groupAverage(
  players: GroupPlayer[],
  get: (p: NonNullable<GroupPlayer["profile"]>) => number | null,
): number | null {
  const values = players.flatMap((p) => {
    const v = p.profile ? get(p.profile) : null;
    return typeof v === "number" && Number.isFinite(v) ? [v] : [];
  });
  return values.length
    ? values.reduce((a, b) => a + b, 0) / values.length
    : null;
}

/** Só IDs do friends.json; qualquer outro → null (a página responde 404). */
export const getPlayerData = cache(
  async (steam64Id: string): Promise<PlayerData | null> => {
    const group = await getGroupData();
    const player = group.players.find((p) => p.steam64_id === steam64Id);
    if (!player) return null;
    if (!player.profile) return { player, group, matches: null };
    const [p, m] = await Promise.all([
      getProfile(steam64Id),
      getMatches(steam64Id),
    ]);
    const outcomes = new Map(
      p.status === "ok"
        ? p.data.recent_matches.map((r) => [r.id, r.outcome])
        : [],
    );
    return {
      player,
      group,
      matches:
        m.status === "ok" ? toMatchRows(m.data, steam64Id, outcomes) : null,
    };
  },
);
