import { describe, expect, it } from 'vitest';
import {
  assess,
  doorCells,
  fetchMySolved,
  fetchProfile,
  profileCacheHeaders,
  profileLine,
  readProfileAnswer,
  type DoorCell,
} from './profile';

const body = {
  login: 'Octo',
  avatarUrl: 'https://example.com/a.png',
  since: '2026-11-20T09:00:00Z',
  doors: [{ door: 1, solvedAt: '2026-12-01T06:30:00Z' }],
  public: true,
  own: false,
};

describe('fetchProfile', () => {
  it('reads the card', async () => {
    let asked = '';
    let headers: HeadersInit | undefined;
    const answer = await fetchProfile('http://api', 'Octo', {
      fetchFn: async (url, init) => {
        asked = String(url);
        headers = init?.headers;
        return new Response(JSON.stringify(body), { status: 200 });
      },
    });
    expect(asked).toBe('http://api/users/Octo');
    expect(headers).toEqual({ Accept: 'application/json' });
    expect(answer).toEqual({
      state: 'found',
      profile: {
        login: 'Octo',
        avatarUrl: 'https://example.com/a.png',
        since: new Date('2026-11-20T09:00:00Z'),
        solved: new Map([[1, new Date('2026-12-01T06:30:00Z')]]),
        public: true,
        own: false,
        leaderboards: [],
      },
    });
  });

  it('sends only the session cookie on', async () => {
    let headers: HeadersInit | undefined;
    await fetchProfile('http://api', 'Octo', {
      session: 'signed.jwt.value',
      fetchFn: async (_, init) => {
        headers = init?.headers;
        return new Response(JSON.stringify({ ...body, public: false, own: true }), { status: 200 });
      },
    });
    expect(headers).toEqual({ Accept: 'application/json', Cookie: 'aocn_session=signed.jwt.value' });
  });

  it("doesn't ask for logins GitHub wouldn't allow", async () => {
    const never = async (): Promise<Response> => {
      throw new Error('asked');
    };
    for (const login of ['', '-octo', 'octo_cat', '../health', 'a'.repeat(40), 'octo%2F']) {
      expect(await fetchProfile('http://api', login, { fetchFn: never })).toEqual({ state: 'missing' });
    }
  });

  it('is unavailable when the API is down', async () => {
    expect(
      await fetchProfile('http://api', 'octo', {
        fetchFn: async () => {
          throw new TypeError('connection refused');
        },
      }),
    ).toEqual({ state: 'unavailable' });
  });
});

describe('fetchMySolved', () => {
  // A fake API: who is logged in (or a status for /me), and their card's answer.
  const api =
    (me: { login: string } | number, card: { status: number; body?: unknown } | 'throws' = { status: 200, body: { ...body, own: true } }) =>
    async (url: RequestInfo | URL) => {
      const path = String(url);
      if (path === '/api/me') {
        return typeof me === 'number' ? new Response('', { status: me }) : new Response(JSON.stringify(me), { status: 200 });
      }
      if (path === '/api/users/Octo') {
        if (card === 'throws') throw new TypeError('offline');
        return new Response(JSON.stringify(card.body ?? null), { status: card.status });
      }
      throw new Error(`unexpected request to ${path}`);
    };

  it('has the doors the visitor fixed, from their own card', async () => {
    expect(await fetchMySolved(api({ login: 'Octo' }))).toEqual(new Set([1]));
  });

  it('has none when nobody is logged in, without asking for a card', async () => {
    expect(await fetchMySolved(api(401))).toEqual(new Set());
  });

  it('has none when the card is not their own', async () => {
    expect(await fetchMySolved(api({ login: 'Octo' }, { status: 200, body }))).toEqual(new Set());
  });

  it('has none when the card is missing, the API is down or the request fails', async () => {
    expect(await fetchMySolved(api({ login: 'Octo' }, { status: 404 }))).toEqual(new Set());
    expect(await fetchMySolved(api({ login: 'Octo' }, { status: 503 }))).toEqual(new Set());
    expect(await fetchMySolved(api({ login: 'Octo' }, { status: 200, body: { nonsense: true } }))).toEqual(new Set());
    expect(await fetchMySolved(api({ login: 'Octo' }, 'throws'))).toEqual(new Set());
  });
});

describe('readProfileAnswer', () => {
  it('reads 404 as missing and 5xx as unavailable', () => {
    expect(readProfileAnswer(404, { error: 'nobody here by that name' })).toEqual({ state: 'missing' });
    expect(readProfileAnswer(503, null)).toEqual({ state: 'unavailable' });
  });

  it('reads a card without a say on who sees it as private and not your own', () => {
    const { public: _, own: __, ...older } = body;
    const answer = readProfileAnswer(200, older);
    expect(answer.state === 'found' && [answer.profile.public, answer.profile.own]).toEqual([false, false]);
  });

  it('reads the leaderboards on a card, and leaves out what makes no sense', () => {
    const answer = readProfileAnswer(200, {
      ...body,
      leaderboards: [{ id: 'AbCdEfGh12345_-x', name: 'Platform Team', rank: 1, members: 12, ranked: 11, final: true }, { name: 'no id' }, null],
    });
    expect(answer.state === 'found' && answer.profile.leaderboards).toEqual([
      { id: 'AbCdEfGh12345_-x', name: 'Platform Team', rank: 1, members: 12, ranked: 11, final: true },
    ]);
  });

  it('throws on nonsense', () => {
    expect(() => readProfileAnswer(200, { login: 'octo' })).toThrow();
    expect(() => readProfileAnswer(400, body)).toThrow();
  });
});

describe('doorCells', () => {
  const openUpTo = (last: number) => (door: number) => door <= last;
  const doors = [1, 3, 5, 7];
  const now = new Date('2026-12-05T12:00:00Z');

  it('marks fixed, open and closed doors', () => {
    const solved = new Map([[3, now]]);
    expect(doorCells(solved, doors, openUpTo(5), now).map((c) => c.state)).toEqual(['open', 'fixed', 'open', 'closed']);
  });

  it("never shows a door as fixed before it's open", () => {
    const solved = new Map([[7, now]]);
    expect(doorCells(solved, doors, openUpTo(5), now)[3]).toEqual({ door: 7, state: 'closed' });
  });
});

describe('profileLine', () => {
  const cells = (...states: DoorCell['state'][]): DoorCell[] => states.map((state, i) => ({ door: i + 1, state }));

  it('fits where the season stands', () => {
    expect(profileLine(cells('closed', 'closed')).message).toBe('Nothing to fix yet. The crew is working on it.');
    expect(profileLine(cells('open', 'closed')).message).toBe('No repairs on record. Yet.');
    expect(profileLine(cells('fixed', 'open', 'open', 'closed')).message).toBe('Fixed 1 of the 3 things the crew broke.');
    expect(profileLine(cells('fixed', 'closed')).mood).toBe('fond');
    expect(profileLine(cells('fixed', 'fixed')).message).toBe('Everything fixed. I am almost impressed.');
  });
});

describe('profileCacheHeaders', () => {
  const found = (own: boolean) => {
    const answer = readProfileAnswer(200, { ...body, own });
    if (answer.state !== 'found') throw new Error('not found');
    return answer;
  };

  it('caches cards and misses on Netlify, never a failure', () => {
    expect(profileCacheHeaders({ state: 'missing' })['Netlify-CDN-Cache-Control']).toBe('public, s-maxage=60');
    expect(profileCacheHeaders(found(false))['Netlify-CDN-Cache-Control']).toBe('public, s-maxage=60');
    expect(profileCacheHeaders({ state: 'unavailable' })).toEqual({ 'Cache-Control': 'no-store' });
  });

  // The 404 everyone else gets for a private card must never be what its owner gets.
  it('keeps a copy per session cookie', () => {
    expect(profileCacheHeaders({ state: 'missing' })['Netlify-Vary']).toBe('cookie=aocn_session');
    expect(profileCacheHeaders(found(false))['Netlify-Vary']).toBe('cookie=aocn_session');
  });

  it("never keeps the owner's own view", () => {
    expect(profileCacheHeaders(found(true))).toEqual({
      'Cache-Control': 'private, no-store',
      'Netlify-CDN-Cache-Control': 'no-store',
    });
  });
});

describe('assess', () => {
  it('climbs the titles with the doors fixed', () => {
    const titles = Array.from({ length: 13 }, (_, fixed) => assess(fixed, 12).title);
    expect(titles).toEqual([
      'Unverified human',
      'Occasionally useful',
      'Occasionally useful',
      'Adequate',
      'Adequate',
      'Adequate',
      'Reliable',
      'Reliable',
      'Reliable',
      'Trusted',
      'Trusted',
      'Trusted',
      'Part of the crew',
    ]);
  });

  it('says how far the next title is', () => {
    expect(assess(4, 12).next).toEqual({ title: 'Reliable', more: 2 });
    expect(assess(11, 12).next).toEqual({ title: 'Part of the crew', more: 1 });
    expect(assess(12, 12).next).toBeUndefined();
  });
});
