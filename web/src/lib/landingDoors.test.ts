import { describe, expect, it } from 'vitest';
import { doorsOf } from './doors';
import { landingDoors, timeUntil } from './landingDoors';

// A season shaped like this year's: twelve doors every other day from Dec 1 2026 at 06:00 CET
// (05:00 UTC).
const { numbers, isDoorOpen } = doorsOf({
  doors: Array.from({ length: 12 }, (_, i) => ({ door: 1 + 2 * i, opensAt: Date.UTC(2026, 11, 1 + 2 * i, 5) })),
  christmasEve: { beforeSeason: Date.UTC(2025, 11, 24, 5), finale: Date.UTC(2026, 11, 24, 5) },
});
const statesAt = (iso: string) => landingDoors(numbers, isDoorOpen, new Date(iso)).map((d) => `${d.door}:${d.state}`);

describe('landingDoors', () => {
  it('lists every door, in order', () => {
    expect(landingDoors(numbers, isDoorOpen, new Date('2026-11-30T12:00:00Z')).map((d) => d.door)).toEqual(numbers);
  });

  it('has door 1 next and the rest closed before the season', () => {
    const states = statesAt('2026-12-01T04:59:59.999Z');
    expect(states[0]).toBe('1:next');
    expect(states.slice(1).every((s) => s.endsWith(':closed'))).toBe(true);
  });

  it('opens door 1 at the exact moment it opens, as the newest, and door 3 is next', () => {
    expect(statesAt('2026-12-01T05:00:00.000Z').slice(0, 3)).toEqual(['1:newest', '3:next', '5:closed']);
  });

  it('keeps one newest door, the ones before it open, and one next', () => {
    expect(statesAt('2026-12-06T12:00:00Z').slice(0, 5)).toEqual(['1:open', '3:open', '5:newest', '7:next', '9:closed']);
  });

  it('has the last door as the newest and none next once every door is open', () => {
    const states = statesAt('2026-12-30T12:00:00Z');
    expect(states.at(-1)).toBe('23:newest');
    expect(states.slice(0, -1).every((s) => s.endsWith(':open'))).toBe(true);
  });
});

describe('landingDoors, fixed', () => {
  const fixedAt = (iso: string, fixed: number[]) =>
    landingDoors(numbers, isDoorOpen, new Date(iso), new Set(fixed))
      .filter((d) => d.fixed)
      .map((d) => d.door);

  it('has no door fixed without results', () => {
    expect(landingDoors(numbers, isDoorOpen, new Date('2026-12-06T12:00:00Z')).some((d) => d.fixed)).toBe(false);
  });

  it('marks the open doors the visitor fixed, the newest too', () => {
    expect(fixedAt('2026-12-06T12:00:00Z', [1, 5])).toEqual([1, 5]);
  });

  it('never marks a door that is not open, whatever the results say', () => {
    expect(fixedAt('2026-12-01T04:59:59.999Z', [1])).toEqual([]);
    expect(fixedAt('2026-12-06T12:00:00Z', [1, 7, 9])).toEqual([1]);
  });
});

describe('timeUntil', () => {
  const SECOND = 1000;
  const MINUTE = 60 * SECOND;
  const HOUR = 60 * MINUTE;
  const DAY = 24 * HOUR;

  it('shows days and hours while a day or more is left', () => {
    expect(timeUntil(4 * DAY + 22 * HOUR + 5 * MINUTE)).toBe('4d 22h');
    expect(timeUntil(DAY)).toBe('1d 00h');
  });

  it('shows hours and minutes on the last day', () => {
    expect(timeUntil(DAY - SECOND)).toBe('23h 59m');
    expect(timeUntil(HOUR)).toBe('1h 00m');
  });

  it('shows minutes and seconds in the last hour', () => {
    expect(timeUntil(HOUR - SECOND)).toBe('59m 59s');
    expect(timeUntil(5 * MINUTE + 9 * SECOND)).toBe('5m 09s');
  });

  it('rounds up, so it never shows 0 before the opening', () => {
    expect(timeUntil(1)).toBe('0m 01s');
    expect(timeUntil(0)).toBe('0m 00s');
    expect(timeUntil(-5 * SECOND)).toBe('0m 00s');
  });
});
