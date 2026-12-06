import { XMLParser } from "fast-xml-parser";
import pLimit from "p-limit";
import { AVATAR_HOSTS } from "@/config/avatar-hosts";

const CACHE_SECONDS = 28800; // 8 h
const TIMEOUT_MS = 10_000;
const init = () => ({
  next: { revalidate: CACHE_SECONDS },
  signal: AbortSignal.timeout(TIMEOUT_MS),
});

// parseTagValue: false — steam64 (17 dígitos) e nomes numéricos ficam como string
export const steamXml = new XMLParser({ parseTagValue: false });

export type SteamPlayer = { avatar: string | null; personaname: string | null };

const str = (v: unknown) =>
  typeof v === "string" && v.trim() ? v.trim() : null;

// Só aceita avatar de host liberado; senão o next/image quebraria a página.
function avatarUrl(v: unknown): string | null {
  const s = str(v);
  if (!s) return null;
  try {
    const u = new URL(s);
    return u.protocol === "https:" && AVATAR_HOSTS.includes(u.hostname)
      ? s
      : null;
  } catch {
    return null;
  }
}

async function fromWebApi(
  ids: string[],
  key: string,
): Promise<Map<string, SteamPlayer>> {
  const out = new Map<string, SteamPlayer>();
  for (let i = 0; i < ids.length; i += 100) {
    const chunk = ids.slice(i, i + 100).join(",");
    const res = await fetch(
      `https://api.steampowered.com/ISteamUser/GetPlayerSummaries/v2/?key=${key}&steamids=${chunk}`,
      init(),
    );
    if (!res.ok) throw new Error(`GetPlayerSummaries HTTP ${res.status}`);
    const players: unknown = (await res.json())?.response?.players;
    for (const p of Array.isArray(players) ? players : []) {
      if (typeof p?.steamid !== "string") continue;
      out.set(p.steamid, {
        avatar: avatarUrl(p.avatarfull),
        personaname: str(p.personaname),
      });
    }
  }
  return out;
}

const xmlLimit = pLimit(3);

async function fromXml(id: string): Promise<SteamPlayer | null> {
  const res = await xmlLimit(() =>
    fetch(`https://steamcommunity.com/profiles/${id}/?xml=1`, init()),
  );
  if (!res.ok) return null;
  const profile = steamXml.parse(await res.text())?.profile;
  if (!profile) return null;
  return {
    avatar: avatarUrl(profile.avatarFull),
    personaname: str(profile.steamID),
  };
}

/**
 * Avatar e nome atuais da Steam, nesta ordem: Web API (com STEAM_API_KEY) →
 * XML público do perfil → null (a UI mostra as iniciais). Nunca lança.
 */
export async function getSteamPlayers(
  ids: string[],
): Promise<Map<string, SteamPlayer>> {
  let found = new Map<string, SteamPlayer>();
  const key = process.env.STEAM_API_KEY;
  if (key) {
    try {
      found = await fromWebApi(ids, key);
    } catch (e) {
      console.error("[steam] GetPlayerSummaries falhou, usando XML", e);
    }
  }
  const missing = ids.filter((id) => !found.has(id));
  await Promise.all(
    missing.map(async (id) => {
      try {
        const p = await fromXml(id);
        if (p) found.set(id, p);
      } catch (e) {
        console.error(`[steam] XML do perfil ${id} falhou`, e);
      }
    }),
  );
  return found;
}

/** Nome exibido: apelido do friends.json → personaname da Steam → nome no Leetify. */
export function displayName(...names: (string | null | undefined)[]): string {
  return names.find((n) => n?.trim())?.trim() ?? "?";
}

/** Iniciais para o avatar de fallback ("zinnk" → "Z", "Ana Lima" → "AL"). */
export function initials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  const letters = parts.length > 1 ? [parts[0], parts.at(-1)!] : parts;
  return letters.map((p) => [...p][0].toUpperCase()).join("") || "?";
}
