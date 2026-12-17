// Limits and invite codes, kept out of index.ts because a Worker's entry
// module may export only handlers and Durable Object classes.

// Invite codes: 8 characters with no 0/O or 1/I, about 40 bits.
export const ALPHABET = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ";
export const CODE_LENGTH = 8;
export const CODE = /^[2-9A-HJ-NP-Z]{8}$/;
export const PIPE_ID = /^[0-9a-f-]{36}$/;
// Guests at once in one game (a party is four; spare seats for reconnects).
export const MAX_GUESTS = 8;
// Guest messages held while the host dials the guest's pipe.
export const MAX_QUEUED = 64;
// A game whose host has been away this long is forgotten.
export const IDLE_MS = 6 * 60 * 60 * 1000;

// "bell-7kq9 m2xp" -> "BELL7KQ9" style: upper case, spaces and dashes dropped.
export function normalizeCode(raw: string): string {
  const code = decodeURIComponent(raw).toUpperCase().replace(/[\s-]/g, "");
  return CODE.test(code) ? code : "";
}
