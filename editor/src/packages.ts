import * as React from "react";
import * as jsxRuntime from "react/jsx-runtime";
import { useEffect, useState } from "react";
import * as kit from "./kit";
import type { CardProps } from "./kit";

// Package cards: each component package may have a card.tsx that draws
// its components' cards. The editor's server bundles it; the page hands
// it React and the kit.
(globalThis as unknown as { __bells: unknown }).__bells = { react: React, jsxRuntime, kit };

export type CardModule = Record<string, React.ComponentType<CardProps> | unknown>;
export type Loaded = { mod?: CardModule; error?: string };

const cache = new Map<string, Promise<Loaded>>();

async function load(pkg: string, version: string): Promise<Loaded> {
  const url = `${location.origin}/api/cards/${encodeURIComponent(pkg)}?v=${version}`;
  try {
    // A failed build answers with the compiler's message, which import()
    // would hide, so look first.
    const r = await fetch(url);
    if (!r.ok) {
      return { error: (await r.text()).trim() || `${r.status} ${r.statusText}` };
    }
    return { mod: (await import(/* @vite-ignore */ url)) as CardModule };
  } catch (e) {
    return { error: String(e) };
  }
}

// usePackageCards loads the card of every package listed, again when its
// version changes.
export function usePackageCards(cards: Record<string, string>): Record<string, Loaded> {
  const [out, setOut] = useState<Record<string, Loaded>>({});
  const key = JSON.stringify(cards);
  useEffect(() => {
    let live = true;
    const entries = Object.entries(cards);
    Promise.all(
      entries.map(([pkg, v]) => {
        const k = pkg + "@" + v;
        if (!cache.has(k)) {
          cache.set(k, load(pkg, v));
        }
        return cache.get(k)!.then((l) => [pkg, l] as const);
      }),
    ).then((done) => live && setOut(Object.fromEntries(done)));
    return () => {
      live = false;
    };
    // key stands for cards.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);
  return out;
}
