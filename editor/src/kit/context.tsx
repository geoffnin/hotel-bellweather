import { createContext, useContext } from "react";
import type { Entity, Json, Schema } from "../api";

// CardEnv is what every card and control can read: the schemas, the
// world's entities, the entity being edited (as it stands in the editor,
// unsaved changes included), and a way to open another entity.
export type CardEnv = {
  schema: Schema;
  entities: Entity[];
  entity: Entity;
  open: (id: string) => void;
};

export const EnvContext = createContext<CardEnv | null>(null);

export function useEnv(): CardEnv {
  const v = useContext(EnvContext);
  if (!v) {
    throw new Error("a card control was drawn outside a card");
  }
  return v;
}

// RootContext holds the whole component a control is part of, which an
// among field's list is read from.
export const RootContext = createContext<Json>(null);
