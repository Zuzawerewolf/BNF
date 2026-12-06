import { afterEach, describe, expect, it, vi } from "vitest";
import friendsJson from "../../data/friends.json";
import { extractSteam64, extractVanity, parseFriends } from "./friends";

const FALLEN = "76561197960690195";
const ZINNK = "76561198344311994";
const steamXml = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><profile>
	<steamID64>${FALLEN}</steamID64>
	<steamID><![CDATA[fln]]></steamID>
</profile>`;

function mockFetch(body: string, ok = true) {
  const fn = vi.fn<typeof fetch>(
    async () => new Response(body, { status: ok ? 200 : 404 }),
  );
  vi.stubGlobal("fetch", fn);
  return fn;
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
});

describe("extractSteam64", () => {
  it.each([
    [`https://leetify.com/app/profile/${ZINNK}`, ZINNK],
    [`https://leetify.com/app/profile/${ZINNK}/`, ZINNK],
    [`https://steamcommunity.com/profiles/${ZINNK}`, ZINNK],
    [`https://steamcommunity.com/profiles/${ZINNK}/?l=pt`, ZINNK],
    [`http://www.steamcommunity.com/profiles/${FALLEN}`, FALLEN],
    ["https://steamcommunity.com/id/fallencs/", null],
    [`https://steamcommunity.com/profiles/${ZINNK}9`, null],
    [`https://example.com/profiles/${ZINNK}`, null],
  ])("%s → %s", (url, id) => expect(extractSteam64(url)).toBe(id));
});

describe("extractVanity", () => {
  it.each([
    ["https://steamcommunity.com/id/fallencs/", "fallencs"],
    ["https://steamcommunity.com/id/fallencs", "fallencs"],
    [`https://steamcommunity.com/profiles/${FALLEN}`, null],
  ])("%s → %s", (url, v) => expect(extractVanity(url)).toBe(v));
});

describe("parseFriends", () => {
  it("usa steam64_id direto, sem chamar a rede", async () => {
    const fetch = mockFetch("");
    const friends = await parseFriends(friendsJson);
    expect(friends).toHaveLength(friendsJson.length);
    expect(friends[0].steam64_id).toBe(ZINNK);
    expect(fetch).not.toHaveBeenCalled();
  });

  it("extrai o ID do link do Leetify", async () => {
    const [f] = await parseFriends([
      { nome: "a", leetify_url: `https://leetify.com/app/profile/${ZINNK}` },
    ]);
    expect(f.steam64_id).toBe(ZINNK);
  });

  it("resolve vanity URL via XML sem STEAM_API_KEY (precisão de 17 dígitos)", async () => {
    vi.stubEnv("STEAM_API_KEY", "");
    const fetch = mockFetch(steamXml);
    const [f] = await parseFriends([
      { nome: "FalleN", steam_url: "https://steamcommunity.com/id/fallencs/" },
    ]);
    expect(f.steam64_id).toBe(FALLEN);
    expect(fetch.mock.calls[0][0]).toBe(
      "https://steamcommunity.com/id/fallencs/?xml=1",
    );
  });

  it("resolve vanity URL via Web API com STEAM_API_KEY", async () => {
    vi.stubEnv("STEAM_API_KEY", "k");
    const fetch = mockFetch(
      JSON.stringify({ response: { steamid: FALLEN, success: 1 } }),
    );
    const [f] = await parseFriends([
      { nome: "FalleN", steam_url: "https://steamcommunity.com/id/fallencs/" },
    ]);
    expect(f.steam64_id).toBe(FALLEN);
    expect(String(fetch.mock.calls[0][0])).toContain("ResolveVanityURL");
  });

  it("falha se a vanity não existir", async () => {
    vi.stubEnv("STEAM_API_KEY", "");
    mockFetch(
      "<response><error>The specified profile could not be found.</error></response>",
    );
    await expect(
      parseFriends([
        { nome: "x", steam_url: "https://steamcommunity.com/id/naoexiste/" },
      ]),
    ).rejects.toThrow(/naoexiste/);
  });

  it("exige nome e ao menos um identificador", async () => {
    await expect(
      parseFriends([{ nome: "", steam64_id: ZINNK }]),
    ).rejects.toThrow(/nome/);
    await expect(parseFriends([{ nome: "a" }])).rejects.toThrow(
      /steam64_id, leetify_url ou steam_url/,
    );
    await expect(
      parseFriends([{ nome: "a", steam64_id: "123" }]),
    ).rejects.toThrow(/17 dígitos/);
  });

  it("rejeita IDs duplicados com os dois nomes", async () => {
    await expect(
      parseFriends([
        { nome: "a", steam64_id: ZINNK },
        {
          nome: "b",
          steam_url: `https://steamcommunity.com/profiles/${ZINNK}`,
        },
      ]),
    ).rejects.toThrow(`steam64_id ${ZINNK} duplicado ("a" e "b")`);
  });
});
