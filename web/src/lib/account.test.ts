import { describe, expect, it, vi } from 'vitest';
import { accountAt, fetchMe, isProfilePath, loginHref, profileHref } from './account';

const opensAt = new Date('2026-12-01T06:00:00+01:00');
const me = { login: 'octo', avatarUrl: 'https://example.com/a.png' };

function answering(status: number, body: unknown): typeof fetch {
  return async () => new Response(JSON.stringify(body), { status });
}

describe('fetchMe', () => {
  it('reads who is logged in', async () => {
    expect(await fetchMe(answering(200, me))).toEqual(me);
  });

  it('is nobody when not logged in', async () => {
    expect(await fetchMe(answering(401, { error: 'not logged in' }))).toBeNull();
  });

  it('is nobody when the API is down or answers nonsense', async () => {
    expect(await fetchMe(answering(503, {}))).toBeNull();
    expect(await fetchMe(answering(200, { login: 42 }))).toBeNull();
    expect(await fetchMe(async () => new Response('<html>', { status: 200 }))).toBeNull();
    expect(
      await fetchMe(async () => {
        throw new TypeError('offline');
      }),
    ).toBeNull();
  });

  it('asks once per page, however many scripts want to know', async () => {
    const asked = vi.fn(answering(200, me));
    vi.stubGlobal('fetch', asked);
    try {
      expect(await Promise.all([fetchMe(), fetchMe()])).toEqual([me, me]);
      expect(await fetchMe()).toEqual(me);
      expect(asked).toHaveBeenCalledTimes(1);
    } finally {
      vi.unstubAllGlobals();
    }
  });
});

describe('accountAt', () => {
  it('hides logging in until door 1 opens', () => {
    expect(accountAt(null, new Date(opensAt.getTime() - 1), opensAt)).toEqual({ state: 'hidden' });
    expect(accountAt(null, opensAt, opensAt)).toEqual({ state: 'loggedOut' });
  });

  it('shows who is logged in, also before door 1', () => {
    expect(accountAt(me, new Date('2026-11-20T12:00:00Z'), opensAt)).toEqual({ state: 'loggedIn', me });
  });
});

describe('loginHref', () => {
  it('comes back to the page', () => {
    expect(loginHref('/doors/3')).toBe('/api/auth/github/login?return=%2Fdoors%2F3');
  });
});

describe('profileHref', () => {
  it('is the card under /u/', () => {
    expect(profileHref('Octo-Cat')).toBe('/u/Octo-Cat');
  });
});

describe('isProfilePath', () => {
  it('is a card under /u/, with or without a trailing slash', () => {
    expect(isProfilePath('/u/Octo-Cat')).toBe(true);
    expect(isProfilePath('/u/Octo-Cat/')).toBe(true);
  });

  it('is nothing else', () => {
    expect(isProfilePath('/u/')).toBe(false);
    expect(isProfilePath('/u/Octo-Cat/card.png')).toBe(false);
    expect(isProfilePath('/doors/3')).toBe(false);
  });
});
