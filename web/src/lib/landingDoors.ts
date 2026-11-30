/**
 * The doors on the landing page at a moment: closed, the next to open (which counts down),
 * open, or the newest open one, which the page shows as today's door; and whether the
 * visitor fixed it. Only from the schedule, which is public, and the visitor's own results:
 * nothing about what is behind a door.
 *
 * The page is prerendered, so its script runs this in the browser with the visitor's clock.
 * The door page itself asks the API, which has the final word.
 */

export type LandingDoorState = 'closed' | 'next' | 'open' | 'newest';

export interface LandingDoor {
  door: number;
  state: LandingDoorState;
  /** Whether the visitor fixed it. Only ever true for an open door. */
  fixed: boolean;
}

export function landingDoors(
  doorNumbers: number[],
  isDoorOpen: (door: number, now: Date) => boolean,
  now: Date,
  /** The doors the visitor fixed, from the API; none when nobody is logged in. */
  fixed: ReadonlySet<number> = new Set(),
): LandingDoor[] {
  const open = doorNumbers.filter((door) => isDoorOpen(door, now));
  const newest = open.at(-1);
  const next = doorNumbers.find((door) => !isDoorOpen(door, now));
  return doorNumbers.map((door) => ({
    door,
    state: door === newest ? 'newest' : open.includes(door) ? 'open' : door === next ? 'next' : 'closed',
    fixed: open.includes(door) && fixed.has(door),
  }));
}

/**
 * How long until a door opens, short enough for a door on a phone: "4d 22h", then "22h 05m"
 * on the last day, then "5m 09s" in the last hour. Rounded up, so it never shows 0 before
 * the door is open.
 */
export function timeUntil(ms: number): string {
  const total = Math.max(0, Math.ceil(ms / 1000));
  const days = Math.floor(total / 86400);
  const hours = Math.floor(total / 3600) % 24;
  const minutes = Math.floor(total / 60) % 60;
  const seconds = total % 60;
  const pad = (n: number) => String(n).padStart(2, '0');
  if (days > 0) return `${days}d ${pad(hours)}h`;
  if (hours > 0) return `${hours}h ${pad(minutes)}m`;
  return `${minutes}m ${pad(seconds)}s`;
}
