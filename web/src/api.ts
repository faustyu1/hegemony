import type { components } from "./schema";
export type Model = components["schemas"];
export type Province = Model["Province"];
export type State = Model["State"] & {
  seasonEndTick?: number;
  canCitizenAction?: boolean;
  worldNews?: { id: number; tick: number; body: string }[];
};
export type MarketList = Model["OrderList"] & {
  items: (Model["OrderList"]["items"][number] & { unitPrice?: number })[];
  prices?: { food: number; industry: number; event?: string };
};
const launch = new URLSearchParams(location.hash.slice(1)).get("tgWebAppData");
export function adminHeaders(): Record<string, string> {
  return launch ? { "X-Telegram-Init-Data": launch } : {};
}
export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`/api/v1${path}`, {
    ...init,
    headers: { ...init?.headers, ...adminHeaders() },
  });
  if (!res.ok) {
    const error = await res.json().catch(() => ({ message: "Нет связи с сервером." }));
    throw new Error(error.message);
  }
  return res.json();
}
export type Commands = {
  [key: `/ruins/${number}/restore`]: Model["Restore"];
  "/countries": Model["Found"];
  [key: `/provinces/${number}/build`]: Model["Build"];
  "/country/policy": Model["Policy"];
  "/country/invites": Model["InviteRequest"];
  "/country/invites/revoke": Model["RevokeRequest"];
  "/country/join": Model["JoinRequest"];
  "/country/recruiting": Model["RecruitingRequest"];
  "/applications": Model["ApplyRequest"];
  [key: `/applications/${number}/decision`]: Model["ReviewApplicationRequest"];
  [key: `/members/${number}/role`]: Model["AssignRequest"];
  "/country/membership": Model["MembershipRequest"];
  "/country/capital": Model["CapitalRequest"];
  "/country/focus": Model["FocusRequest"];
  [key: `/buildings/${number}/demolish`]: Model["DemolishRequest"];
  "/bridges": Model["BridgeRequest"];
  "/colonies": Model["ColonizeRequest"];
  [key: `/provinces/${number}/recruit`]: Model["RecruitRequest"];
  "/orders": Model["OrderRequest"];
  "/strikes": Model["StrikeRequest"];
  "/resistance": Model["RevoltRequest"];
  "/alliances": Model["AllianceRequest"];
  "/alliance/invitations": Model["AllyRequest"];
  [key: `/alliance/invitations/${number}/decision`]: Model["ReviewAllyRequest"];
  "/alliance/members": Model["RemoveAllyRequest"];
  "/alliance/deposits": Model["DepositRequest"];
  "/pacts": Model["PactRequest"];
  [key: `/pacts/${number}/decision`]: Model["ReviewPactRequest"];
  "/market/orders": Model["Order"];
  [key: `/market/orders/${number}/decision`]: Model["SettleOrderRequest"];
  "/market/contracts": Model["Contract"];
  [key: `/market/contracts/${number}/decision`]: Model["SettleContractRequest"];
  "/admin/actions": Model["AdminAction"];
  "/country/messages": Model["MessageRequest"];
  [key: `/country/messages/${number}/vote`]: Model["VoteRequest"];
  "/country/citizen-action": { kind: "work" | "festival" | "mobilize" };
};
export function command<P extends keyof Commands>(path: P, data: Commands[P]) {
  const init = {
    method: path === "/country/policy" ? "PUT" : "POST",
    headers: { "Content-Type": "application/json", "Idempotency-Key": crypto.randomUUID() },
    body: JSON.stringify(data),
  };
  const send = () =>
    request<
      P extends "/admin/actions"
        ? Model["AdminResult"]
        : P extends "/country/invites"
          ? Model["Invite"]
          : Model["Receipt"]
    >(path, init);
  return send().catch((e: unknown) => {
    if (e instanceof TypeError) return send();
    throw e;
  });
}
export function amount(n: number, plus = false) {
  return new Intl.NumberFormat("ru-RU", {
    maximumFractionDigits: 2,
    minimumFractionDigits: n % 100 === 0 ? 0 : 2,
    signDisplay: plus ? "exceptZero" : "auto",
  }).format(n / 100);
}

export class AuthRequired extends Error {}
export async function readWorld(passive: boolean, tag: string) {
  const res = await fetch(passive ? "/api/v1/state?passive=true" : "/api/v1/state", {
    headers: { ...adminHeaders(), ...(passive && tag ? { "If-None-Match": tag } : {}) },
  });
  const epoch = Number(res.headers.get("X-Server-Time") || Date.now()) - performance.now();
  if (res.status === 304) return { epoch };
  if (res.status === 401) throw new AuthRequired((await res.json()).code);
  if (!res.ok) throw Error("Мир недоступен");
  return { epoch, state: (await res.json()) as State, tag: res.headers.get("ETag") ?? "" };
}
