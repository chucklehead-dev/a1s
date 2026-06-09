declare module "@antithesishq/bombadil/terminal" {
  import type { Cell } from "@antithesishq/bombadil";

  export type JsonPrimitive = string | number | boolean | null;
  export type JSON = JsonPrimitive | JSON[] | { [key: string]: JSON };

  export type Size = {
    columns: number;
    rows: number;
  };

  export type Action =
    | { TypeText: { text: string } }
    | { PressKey: { code: number } }
    | { Resize: { size: Size } }
    | { ScrollUp: object }
    | { ScrollDown: object };

  export type Tree<T> =
    | { value: T }
    | { branches: [number, Tree<T>][] };

  export interface ActionGenerator<A = Action> {
    generate(): Tree<A>;
  }

  export interface State {
    size: Size;
    rows: string[];
    scrollback: string[];
    scrollOffset: number;
    terminated: boolean;
    lastAction: Action | null;
  }

  export function extract<T extends JSON>(
    query: (state: State) => T,
  ): Cell<T>;

  export function actions(
    generate: () => Tree<Action> | Action[],
  ): ActionGenerator<Action>;

  export function weighted(
    value: [number, Action | ActionGenerator<Action>][],
  ): ActionGenerator<Action>;
}
