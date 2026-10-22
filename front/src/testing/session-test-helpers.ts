/**
 * Helpers for specs about the browser session: a token the front can decode, and a browser clock
 * that is off. The clock is jasmine's mock clock, so `new Date()` and `Date.now()` both follow it.
 */
export const DAY_MS = 24 * 60 * 60 * 1000;

/** Local storage key under which TokenService keeps the token (LocalStorageService prefix + key). */
export const STORED_TOKEN_KEY = 'mydocker_token';

let clockInstalled = false;

function base64Url(value: object): string {
  return btoa(JSON.stringify(value)).replace(/=+$/, '').replace(/\+/g, '-').replace(/\//g, '_');
}

/** A JWT shaped like the back's, expiring at the given epoch milliseconds. Not signed: the front never checks. */
export function jwtExpiringAt(expiresAtMs: number): string {
  const payload = {
    sub: 'recette-user',
    email: 'recette-user@example.org',
    origin: 'CAS',
    iss: 'mydocker',
    jti: 'recette-token',
    iat: Math.floor((expiresAtMs - DAY_MS) / 1000),
    nbf: Math.floor((expiresAtMs - DAY_MS) / 1000),
    exp: Math.floor(expiresAtMs / 1000),
  };
  return `${base64Url({ alg: 'HS256', typ: 'JWT' })}.${base64Url(payload)}.signature`;
}

/** Moves the browser clock by `offsetMs` (positive: ahead, negative: behind). Undo with restoreBrowserClock. */
export function setBrowserClock(offsetMs: number): void {
  const shifted = new Date(Date.now() + offsetMs);
  jasmine.clock().install();
  clockInstalled = true;
  jasmine.clock().mockDate(shifted);
}

export function restoreBrowserClock(): void {
  if (clockInstalled) {
    jasmine.clock().uninstall();
    clockInstalled = false;
  }
}
