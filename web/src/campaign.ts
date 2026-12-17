import { type InjectionKey, inject } from "vue";
import type { Commands, Council, Leaderboard, Model, Province, State } from "./api";
export const roles: Record<Model["Role"], string> = {
  owner: "Правитель",
  general: "Генерал",
  minister_economy: "Министр экономики",
  minister_foreign: "Министр иностранных дел",
  citizen: "Житель",
};
export const kinds = { soldier: "Пехота", tank: "Танки", cruiser: "Крейсеры" };
export const events: Record<string, string> = {
  drought: "Засуха",
  winter: "Зима",
  boom: "Торговый бум",
  summit: "Саммит",
};
export type Session = {
  state: State;
  current: Province;
  ranking: Leaderboard;
  relations: Model["Relations"];
  council?: Council;
  contracts: Model["ContractList"]["items"];
  locked: boolean;
  send: <P extends keyof Commands>(path: P, data: Commands[P], question?: string) => Promise<boolean>;
  locate: (id: number) => void;
  openProfile: (actorId: number) => void;
  name: (id: number) => string;
};
export const sessionKey: InjectionKey<Session> = Symbol("world");
export function useSession() {
  const session = inject(sessionKey);
  if (!session) throw Error("Мир недоступен");
  return session;
}
