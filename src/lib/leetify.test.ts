import { afterEach, describe, expect, it, vi } from "vitest";
import { hasFixtures, makeProfile, matchesFixture } from "@/test/data";
import { getMatches, getProfile, matchesSchema } from "./leetify";

const ZINNK = "76561198344311994";
const OTHER = "76561197960690195";
const profileFixture = makeProfile();

function mockFetch(...responses: (() => Response)[]) {
  const fn = vi.fn<typeof fetch>(async () =>
    (responses.length > 1 ? responses.shift()! : responses[0])(),
  );
  vi.stubGlobal("fetch", fn);
  return fn;
}
const json =
  (body: unknown, status = 200) =>
  () =>
    new Response(JSON.stringify(body), {
      status,
      headers: { date: "Sat, 05 Dec 2026 12:00:00 GMT" },
    });

afterEach(() => {
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
  vi.useRealTimers();
});

describe.skipIf(!hasFixtures)("USE_FIXTURES=1 (fixtures/ local)", () => {
  it("valida os fixtures reais contra os schemas", async () => {
    vi.stubEnv("USE_FIXTURES", "1");
    const p = await getProfile(ZINNK);
    const m = await getMatches(ZINNK);
    expect(p.status).toBe("ok");
    expect(m.status).toBe("ok");
    if (p.status === "ok") expect(p.data.ranks.leetify).toBe(1.43);
    if (m.status === "ok") expect(m.data).toHaveLength(100);
  });

  it("ID sem fixture → not_found", async () => {
    vi.stubEnv("USE_FIXTURES", "1");
    expect((await getProfile(OTHER)).status).toBe("not_found");
  });
});

describe("API", () => {
  it("envia _leetify_key só quando LEETIFY_API_KEY existe", async () => {
    vi.stubEnv("USE_FIXTURES", "");
    vi.stubEnv("LEETIFY_API_KEY", "");
    const fetch = mockFetch(json(profileFixture));
    await getProfile(ZINNK);
    vi.stubEnv("LEETIFY_API_KEY", "abc");
    await getProfile(ZINNK);
    const headers = fetch.mock.calls.map(
      (c) => c[1]?.headers as Record<string, string>,
    );
    expect(headers[0]._leetify_key).toBeUndefined();
    expect(headers[1]._leetify_key).toBe("abc");
    expect(fetch.mock.calls[0][0]).toBe(
      `https://api-public.cs-prod.leetify.com/v3/profile?steam64_id=${ZINNK}`,
    );
    expect(fetch.mock.calls[0][1]).toMatchObject({
      next: { revalidate: 28800 },
    });
  });

  it("usa o header date como horário da busca", async () => {
    vi.stubEnv("USE_FIXTURES", "");
    mockFetch(json(profileFixture));
    const r = await getProfile(ZINNK);
    expect(r.status === "ok" && r.fetchedAt).toBe("2026-12-05T12:00:00.000Z");
  });

  it("404 → not_found", async () => {
    vi.stubEnv("USE_FIXTURES", "");
    mockFetch(json({}, 404));
    expect((await getProfile(ZINNK)).status).toBe("not_found");
  });

  it("privacy_mode diferente de public → private", async () => {
    vi.stubEnv("USE_FIXTURES", "");
    mockFetch(json({ ...profileFixture, privacy_mode: "private" }));
    expect((await getProfile(ZINNK)).status).toBe("private");
  });

  it("resposta fora do schema → error, sem lançar", async () => {
    vi.stubEnv("USE_FIXTURES", "");
    vi.spyOn(console, "error").mockImplementation(() => {});
    mockFetch(json({ privacy_mode: "public" }));
    expect((await getProfile(ZINNK)).status).toBe("error");
  });

  it("429 tenta de novo com backoff e desiste após 3 tentativas", async () => {
    vi.stubEnv("USE_FIXTURES", "");
    vi.spyOn(console, "error").mockImplementation(() => {});
    vi.useFakeTimers();
    const ok = mockFetch(json({}, 429), json(profileFixture));
    const first = getProfile(ZINNK);
    await vi.runAllTimersAsync();
    expect((await first).status).toBe("ok");
    expect(ok).toHaveBeenCalledTimes(2);

    const fail = mockFetch(json({}, 429));
    const second = getProfile(ZINNK);
    await vi.runAllTimersAsync();
    expect((await second).status).toBe("error");
    expect(fail).toHaveBeenCalledTimes(3);
  });

  it("nunca roda mais de 3 requisições ao mesmo tempo", async () => {
    vi.stubEnv("USE_FIXTURES", "");
    let active = 0;
    let peak = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>(async () => {
        peak = Math.max(peak, ++active);
        await new Promise((r) => setTimeout(r, 5));
        active--;
        return json(profileFixture)();
      }),
    );
    await Promise.all(Array.from({ length: 8 }, () => getProfile(ZINNK)));
    expect(peak).toBe(3);
  });
});

describe.skipIf(!hasFixtures)("matchesSchema (fixtures/ local)", () => {
  it("aceita trades null (visto na API real)", () => {
    const [m] = structuredClone(matchesFixture) as {
      stats: Record<string, unknown>[];
    }[];
    for (const k of Object.keys(m.stats[0])) {
      if (k.startsWith("trade")) m.stats[0][k] = null;
    }
    expect(matchesSchema.safeParse([m]).success).toBe(true);
  });
});
