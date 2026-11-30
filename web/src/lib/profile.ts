/**
 * The profile card (/u/<login>): what the API says about someone, which doors to show as
 * fixed, and what POLARIS-7 makes of it.
 *
 * A card is private until its owner makes it public. The API decides who sees it: everyone
 * else gets the same 404 as for a login nobody has. So the visitor's session goes along, and
 * the owner's own view, the only one that differs, is kept out of every cache.
 */
import { fetchMe } from './account';
import { SESSION_COOKIE } from './doorPage';
import type { PolaMood } from './polaFace';

export interface Profile {
  login: string;
  avatarUrl: string;
  /** When they first logged in or sent a result. */
  since: Date;
  /** The doors they fixed, by door, with when they first passed. Only doors that are open. */
  solved: Map<number, Date>;
  /** Whether everyone may see the card. Only its owner ever sees false. */
  public: boolean;
  /** Whether it's the card of who asked. */
  own: boolean;
  /** The leaderboards they're in that who asked may see, with their rank on each. */
  leaderboards: CardLeaderboard[];
}

export interface CardLeaderboard {
  id: string;
  name: string;
  rank: number;
  members: number;
  /** How many members have a place: what rank is out of. */
  ranked: number;
  final: boolean;
}

export type ProfileAnswer = { state: 'found'; profile: Profile } | { state: 'missing' } | { state: 'unavailable' };

/** What GitHub allows in a login; the API checks the same. */
const GITHUB_LOGIN = /^[A-Za-z0-9][A-Za-z0-9-]{0,38}$/;

/**
 * Asks the API for someone's card. With a session (the visitor's session cookie), the owner
 * gets their card even while it's private. A login GitHub wouldn't allow is missing without
 * asking.
 */
export async function fetchProfile(
  apiUrl: string,
  login: string,
  { session, fetchFn = fetch }: { session?: string; fetchFn?: typeof fetch } = {},
): Promise<ProfileAnswer> {
  if (!GITHUB_LOGIN.test(login)) {
    return { state: 'missing' };
  }
  let response: Response;
  try {
    // Only the session cookie goes on, none of the visitor's other cookies.
    const headers: Record<string, string> = { Accept: 'application/json' };
    if (session) {
      headers.Cookie = `${SESSION_COOKIE}=${session}`;
    }
    response = await fetchFn(`${apiUrl}/users/${login}`, { headers });
  } catch {
    return { state: 'unavailable' };
  }
  return readProfileAnswer(response.status, await response.json().catch(() => null));
}

/**
 * The doors the visitor fixed, for the landing page's checkmarks: asked from the browser
 * after the page is shown, so the prerendered page stays the same for everyone. Their own
 * card, through the /api proxy with their session cookie: who is logged in, then their card,
 * which the API gives its owner even while it's private. Nobody logged in, an answer that
 * isn't their own card, or anything failing: no doors, and the page looks as it would
 * logged out.
 */
export async function fetchMySolved(fetchFn?: typeof fetch): Promise<Set<number>> {
  const me = await fetchMe(fetchFn);
  if (!me) {
    return new Set();
  }
  try {
    const response = await (fetchFn ?? fetch)(`/api/users/${encodeURIComponent(me.login)}`, {
      headers: { Accept: 'application/json' },
    });
    const answer = readProfileAnswer(response.status, await response.json().catch(() => null));
    return answer.state === 'found' && answer.profile.own ? new Set(answer.profile.solved.keys()) : new Set();
  } catch {
    return new Set();
  }
}

/** Reads the API's answer to GET /users/{login}. An answer that makes no sense throws. */
export function readProfileAnswer(status: number, body: unknown): ProfileAnswer {
  if (status === 404) {
    return { state: 'missing' };
  }
  if (status >= 500 || status === 429) {
    return { state: 'unavailable' };
  }
  const b = (body ?? {}) as Record<string, unknown>;
  if (status !== 200 || typeof b.login !== 'string' || typeof b.since !== 'string' || !Array.isArray(b.doors)) {
    throw new Error(`The API answered ${status} for a profile`);
  }
  const solved = new Map<number, Date>();
  for (const d of b.doors as Record<string, unknown>[]) {
    if (typeof d?.door === 'number' && typeof d.solvedAt === 'string') {
      solved.set(d.door, new Date(d.solvedAt));
    }
  }
  return {
    state: 'found',
    profile: {
      login: b.login,
      avatarUrl: typeof b.avatarUrl === 'string' ? b.avatarUrl : '',
      since: new Date(b.since),
      solved,
      public: b.public === true,
      own: b.own === true,
      leaderboards: (Array.isArray(b.leaderboards) ? (b.leaderboards as Record<string, unknown>[]) : [])
        .filter((l) => typeof l?.id === 'string' && typeof l.name === 'string')
        .map((l) => ({
          id: l.id as string,
          name: l.name as string,
          rank: typeof l.rank === 'number' ? l.rank : 0,
          members: typeof l.members === 'number' ? l.members : 0,
          ranked: typeof l.ranked === 'number' ? l.ranked : 0,
          final: l.final === true,
        })),
    },
  };
}

export interface DoorCell {
  door: number;
  /** fixed: open and passed. open: open, not passed yet. closed: not open yet. */
  state: 'fixed' | 'open' | 'closed';
}

/** One cell per door in the schedule, by the doors' numbers, for the strip on the card. */
export function doorCells(
  solved: Map<number, Date>,
  doorNumbers: number[],
  isDoorOpen: (door: number, now: Date) => boolean,
  now: Date,
): DoorCell[] {
  return doorNumbers.map((door) => {
    if (!isDoorOpen(door, now)) {
      return { door, state: 'closed' };
    }
    return { door, state: solved.has(door) ? 'fixed' : 'open' };
  });
}

/** POLARIS-7's line on someone's card, from how many doors are open and how many they fixed. */
export function profileLine(cells: DoorCell[]): { mood: PolaMood; message: string } {
  const open = cells.filter((c) => c.state !== 'closed').length;
  const fixed = cells.filter((c) => c.state === 'fixed').length;
  if (open === 0) {
    return { mood: 'neutral', message: 'Nothing to fix yet. The crew is working on it.' };
  }
  if (fixed === 0) {
    return { mood: 'annoyed', message: 'No repairs on record. Yet.' };
  }
  if (fixed === cells.length) {
    return { mood: 'fond', message: 'Everything fixed. I am almost impressed.' };
  }
  if (fixed === open) {
    return { mood: 'fond', message: `Fixed everything the crew broke so far. They will break more.` };
  }
  return { mood: 'neutral', message: `Fixed ${fixed} of the ${open} things the crew broke.` };
}

/** How long the rendered card may stay in Netlify's cache: a new pass shows up after this. */
export const PROFILE_CDN_SECONDS = 60;

/**
 * Cache headers for the rendered card. Browsers always ask again; Netlify keeps a copy of
 * what everyone sees, by session cookie, so the copy for everyone else (a 404, while the
 * card is private) never reaches the owner. The owner's own view isn't kept anywhere.
 */
export function profileCacheHeaders(answer: ProfileAnswer): Record<string, string> {
  if (answer.state === 'unavailable') {
    return { 'Cache-Control': 'no-store' };
  }
  if (answer.state === 'found' && answer.profile.own) {
    return { 'Cache-Control': 'private, no-store', 'Netlify-CDN-Cache-Control': 'no-store' };
  }
  return {
    'Cache-Control': 'public, max-age=0, must-revalidate',
    'Netlify-CDN-Cache-Control': `public, s-maxage=${PROFILE_CDN_SECONDS}`,
    'Netlify-Vary': `cookie=${SESSION_COOKIE}`,
  };
}

/** What POLARIS-7 makes of someone, by how many doors they fixed. */
export interface Assessment {
  title: string;
  mood: PolaMood;
  line: string;
  /** The next title and how many more doors it takes; none once every door is fixed. */
  next?: { title: string; more: number };
}

/** Her titles, from the fewest doors fixed. The last one takes every door. */
const TITLES: { from: number | 'all'; title: string; mood: PolaMood; line: string }[] = [
  { from: 0, title: 'Unverified human', mood: 'neutral', line: 'Has not fixed anything yet. Has not broken anything either.' },
  { from: 1, title: 'Occasionally useful', mood: 'neutral', line: 'Fixed something once. I made a note.' },
  { from: 3, title: 'Adequate', mood: 'neutral', line: 'You fix more than the crew breaks. That is rarer than it sounds.' },
  { from: 6, title: 'Reliable', mood: 'fond', line: 'I have stopped double-checking your work. Mostly.' },
  { from: 9, title: 'Trusted', mood: 'fond', line: 'I would let you near production. Unsupervised, even.' },
  { from: 'all', title: 'Part of the crew', mood: 'fond', line: 'You are one of them now. Please do not start breaking things.' },
];

/** Her assessment of someone who fixed `fixed` of `doorCount` doors. */
export function assess(fixed: number, doorCount: number): Assessment {
  const from = (t: (typeof TITLES)[number]) => (t.from === 'all' ? doorCount : t.from);
  const index = TITLES.findLastIndex((t) => fixed >= from(t));
  const { title, mood, line } = TITLES[index];
  const next = TITLES[index + 1];
  return next ? { title, mood, line, next: { title: next.title, more: from(next) - fixed } } : { title, mood, line };
}
