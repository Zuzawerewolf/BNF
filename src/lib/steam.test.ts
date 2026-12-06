import { afterEach, describe, expect, it, vi } from "vitest";
import { displayName, initials } from "./names";
import { getSteamPlayers } from "./steam";

const A = "76561198344311994";
const B = "76561197960690195";
const AV = "https://avatars.akamai.steamstatic.com/abc_full.jpg";
const xml = (id: string, name: string, avatar = AV) =>
  `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><profile>
	<steamID64>${id}</steamID64>
	<steamID><![CDATA[${name}]]></steamID>
	<avatarFull><![CDATA[${avatar}]]></avatarFull>
</profile>`;

function mockFetch(handler: (url: string) => Response) {
  const fn = vi.fn<typeof fetch>(async (url) => handler(String(url)));
  vi.stubGlobal("fetch", fn);
  return fn;
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
  vi.restoreAllMocks();
});

describe("getSteamPlayers", () => {
  it("com STEAM_API_KEY: uma chamada GetPlayerSummaries para todos", async () => {
    vi.stubEnv("STEAM_API_KEY", "k");
    const fetch = mockFetch(
      () =>
        new Response(
          JSON.stringify({
            response: {
              players: [
                { steamid: A, personaname: "zinnk", avatarfull: AV },
                { steamid: B, personaname: "fln", avatarfull: AV },
              ],
            },
          }),
        ),
    );
    const r = await getSteamPlayers([A, B]);
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(String(fetch.mock.calls[0][0])).toContain(`steamids=${A},${B}`);
    expect(r.get(B)).toEqual({ avatar: AV, personaname: "fln" });
  });

  it("sem chave: XML por perfil, nome numérico continua string", async () => {
    vi.stubEnv("STEAM_API_KEY", "");
    mockFetch((url) => new Response(xml(url.includes(A) ? A : B, "1337")));
    const r = await getSteamPlayers([A, B]);
    expect(r.get(A)).toEqual({ avatar: AV, personaname: "1337" });
  });

  it("Web API falha → cai para o XML", async () => {
    vi.stubEnv("STEAM_API_KEY", "k");
    vi.spyOn(console, "error").mockImplementation(() => {});
    mockFetch((url) =>
      url.includes("api.steampowered.com")
        ? new Response("", { status: 500 })
        : new Response(xml(A, "zinnk")),
    );
    expect((await getSteamPlayers([A])).get(A)?.personaname).toBe("zinnk");
  });

  it("perfil inexistente ou erro de rede → ausente, sem lançar", async () => {
    vi.stubEnv("STEAM_API_KEY", "");
    vi.spyOn(console, "error").mockImplementation(() => {});
    mockFetch((url) => {
      if (url.includes(A)) throw new TypeError("fetch failed");
      return new Response("<response><error>not found</error></response>");
    });
    const r = await getSteamPlayers([A, B]);
    expect(r.size).toBe(0);
  });

  it("avatar de host não liberado vira null", async () => {
    vi.stubEnv("STEAM_API_KEY", "");
    mockFetch(() => new Response(xml(A, "x", "https://evil.example/a.jpg")));
    expect((await getSteamPlayers([A])).get(A)?.avatar).toBeNull();
  });
});

describe("displayName", () => {
  it("apelido → personaname → nome no Leetify", () => {
    expect(displayName("Zé", "zinnk", "z")).toBe("Zé");
    expect(displayName("  ", "zinnk", "z")).toBe("zinnk");
    expect(displayName(undefined, null, "z")).toBe("z");
  });
});

describe("initials", () => {
  it.each([
    ["zinnk", "Z"],
    ["ana maria lima", "AL"],
    ["  ", "?"],
    ["élan", "É"],
  ])("%s → %s", (n, i) => expect(initials(n)).toBe(i));
});
