import { XMLParser } from "fast-xml-parser";
import { z } from "zod";
import friendsJson from "../../data/friends.json";

const STEAM64 = /^\d{17}$/;
const CACHE_SECONDS = 28800; // 8 h, limite das diretrizes do Leetify

export const friendSchema = z
  .object({
    nome: z.string().trim().min(1, "nome é obrigatório"),
    steam64_id: z
      .string()
      .regex(STEAM64, "steam64_id precisa ter 17 dígitos")
      .optional(),
    leetify_url: z.url().optional(),
    steam_url: z.url().optional(),
  })
  .refine((f) => f.steam64_id || f.leetify_url || f.steam_url, {
    message: "informe steam64_id, leetify_url ou steam_url",
  });

export const friendsSchema = z.array(friendSchema);

export type FriendInput = z.infer<typeof friendSchema>;
export type Friend = FriendInput & { steam64_id: string };

/** steam64_id de leetify.com/app/profile/{id} ou steamcommunity.com/profiles/{id}. */
export function extractSteam64(url: string): string | null {
  const m = url.match(
    /^https?:\/\/(?:www\.)?(?:leetify\.com\/app\/profile|steamcommunity\.com\/profiles)\/(\d{17})(?:[/?#]|$)/i,
  );
  return m ? m[1] : null;
}

/** Apelido de steamcommunity.com/id/{apelido}. */
export function extractVanity(url: string): string | null {
  const m = url.match(
    /^https?:\/\/(?:www\.)?steamcommunity\.com\/id\/([^/?#]+)/i,
  );
  return m ? decodeURIComponent(m[1]) : null;
}

// parseTagValue: false — o steam64 tem 17 dígitos e perderia precisão como number
const xml = new XMLParser({ parseTagValue: false });

export async function resolveVanity(vanity: string): Promise<string> {
  const key = process.env.STEAM_API_KEY;
  const init = { next: { revalidate: CACHE_SECONDS } };
  let id: unknown;
  if (key) {
    const url = `https://api.steampowered.com/ISteamUser/ResolveVanityURL/v1/?key=${key}&vanityurl=${encodeURIComponent(vanity)}`;
    const res = await fetch(url, init);
    if (!res.ok)
      throw new Error(`ResolveVanityURL HTTP ${res.status} para "${vanity}"`);
    id = (await res.json())?.response?.steamid;
  } else {
    const url = `https://steamcommunity.com/id/${encodeURIComponent(vanity)}/?xml=1`;
    const res = await fetch(url, init);
    if (!res.ok)
      throw new Error(`Steam XML HTTP ${res.status} para "${vanity}"`);
    id = xml.parse(await res.text())?.profile?.steamID64;
  }
  if (typeof id !== "string" || !STEAM64.test(id)) {
    throw new Error(`não foi possível resolver o perfil Steam "${vanity}"`);
  }
  return id;
}

async function resolveId(f: FriendInput): Promise<string> {
  if (f.steam64_id) return f.steam64_id;
  for (const url of [f.leetify_url, f.steam_url]) {
    const id = url && extractSteam64(url);
    if (id) return id;
  }
  const vanity = f.steam_url && extractVanity(f.steam_url);
  if (vanity) return resolveVanity(vanity);
  throw new Error(`"${f.nome}": link não reconhecido, informe steam64_id`);
}

/** Valida a lista, resolve os IDs e falha com mensagem clara em duplicados. */
export async function parseFriends(raw: unknown): Promise<Friend[]> {
  const parsed = friendsSchema.safeParse(raw);
  if (!parsed.success) {
    throw new Error(
      `data/friends.json inválido:\n${z.prettifyError(parsed.error)}`,
    );
  }
  const friends = await Promise.all(
    parsed.data.map(async (f) => ({ ...f, steam64_id: await resolveId(f) })),
  );
  const seen = new Map<string, string>();
  for (const f of friends) {
    const other = seen.get(f.steam64_id);
    if (other) {
      throw new Error(
        `data/friends.json: steam64_id ${f.steam64_id} duplicado ("${other}" e "${f.nome}")`,
      );
    }
    seen.set(f.steam64_id, f.nome);
  }
  return friends;
}

/** Única fonte de IDs do site. */
export function getFriends(): Promise<Friend[]> {
  return parseFriends(friendsJson);
}
