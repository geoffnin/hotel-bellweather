import type { ComponentType, Obj } from "../api";

// CardProps is what a package's card gets: the component's value as JSON
// (field names as in schema.proto), a way to change it, and its type with
// the fields' schema and comments. useEnv() gives the rest.
export type CardProps = {
  value: Obj;
  onChange: (v: Obj) => void;
  type: ComponentType;
};
