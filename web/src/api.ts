import type { components } from "./schema";
export type Model = components["schemas"];
export type Province = Model["Province"];
export type ReadyState = {
  ready: boolean;
  count: number;
  total: number;
};

export type Nomination = {
  title: string;
  countryName: string;
  color: string;
  value: string;
};

export type RankedCountry = Model["Leaderboard"]["countries"][number] & {
  isBot?: boolean;
  botStyle?: string;
  hubs?: number;
};

export type Leaderboard = Omit<Model["Leaderboard"], "countries"> & {
  countries: RankedCountry[];
  nominations?: Nomination[];
};

export type TimelapseData = {
  frames: { tick: number; owners: number[] }[];
  countries: Record<string, { name: string; color: string }>;
};

export type AntiBotConfig = {
  enabled: boolean;
  requireTelegram: boolean;
  requireAvatar: boolean;
  requireUsername: boolean;
  requirePremium: boolean;
  allowedLanguages?: string[];
};

export type AdminPlayer = {
  actor: number;
  username: string;
  displayName: string;
  telegramId: number;
  hasAvatar: boolean;
  isPremium: boolean;
  language: string;
  banned: boolean;
  banReason: string;
  bannedAt?: string;
  createdAt: string;
};

export type PlayerProfile = {
  actor: number;
  displayName: string;
  username?: string;
  showUsername?: boolean;
  avatarUrl?: string;
  hasAvatar: boolean;
  isPremium: boolean;
  createdAt: string;
  isMe: boolean;
  banned?: boolean;
  stats: {
    roomsPlayed: number;
    roomsActive: number;
    roomsFinished: number;
    wins: number;
    countriesFounded: number;
    bestPoints: number;
    totalCaptures: number;
    totalTrades: number;
  };
};

export type CouncilMessage = Model["Council"]["messages"][number] & {
  authorName?: string;
  authorAvatar?: string;
};

export type Council = Omit<Model["Council"], "messages"> & {
  messages: CouncilMessage[];
};

export type State = Model["State"] & {
  roomName?: string;
  isHost?: boolean;
  isAdmin?: boolean;
  seasonEndTick?: number;
  canCitizenAction?: boolean;
  latestChatId?: number;
  latestChatActor?: number;
  forecast?: Model["Report"];
  ready?: ReadyState;
  worldNews?: { id: number; tick: number; body: string }[];
};
export type MarketList = Model["OrderList"] & {
  items: (Model["OrderList"]["items"][number] & { unitPrice?: number })[];
  prices?: { food: number; industry: number; event?: string };
};

export type WaterMode = "landlocked" | "continent" | "archipelago" | "islands";

export interface MapConfig {
  seed: number;
  provinces: number;
  waterMode: WaterMode;
  islandness: number;
  rivers: number;
  hills: number;
}

export interface MapStats {
  provinces: number;
  islands: number;
  coast: number;
  hills: number;
  plains: number;
  rivers: number;
  special: number;
  grandHubs?: number;
}

export interface WorldPoint {
  x: number;
  y: number;
}

export interface WorldProvince {
  id: number;
  name: string;
  terrain: string;
  modifier: string;
  center: WorldPoint;
  polygon: WorldPoint[];
}

export interface WorldBorder {
  a: number;
  b: number;
  river: boolean;
  bridge: boolean;
}

export interface WorldMap {
  provinces: WorldProvince[];
  borders: WorldBorder[];
}

export interface RoomSummary {
  id: number;
  code: string;
  name: string;
  visibility: "public" | "private";
  status: "lobby" | "running" | "finished";
  hostActor: number;
  hostName: string;
  playersCount: number;
  maxPlayers: number;
  botsCount?: number;
  allowLateJoin: boolean;
  seasonDays: number;
  tickIntervalMinutes: number;
  nightPause: boolean;
  tick: number;
  revision: number;
  mapConfig: MapConfig;
  mapStats: MapStats;
  antiBot?: AntiBotConfig;
  isMember: boolean;
  isHost: boolean;
  createdAt: string;
}

export interface RoomMember {
  actor: number;
  name: string;
  role: "host" | "player";
  joinedAt: string;
}

export interface RoomDetail extends RoomSummary {
  map: WorldMap;
  members: RoomMember[];
}

export interface MeProfile {
  actor: number;
  displayName: string;
  username?: string;
  showUsername?: boolean;
  avatarUrl?: string;
  webSession: boolean;
  botName?: string;
  isAdmin?: boolean;
  notifyDm?: boolean;
  hasTelegram?: boolean;
}

export interface RoomConfigInput {
  name: string;
  visibility: "public" | "private";
  maxPlayers: number;
  botsCount?: number;
  allowLateJoin: boolean;
  seasonDays: number;
  tickIntervalMinutes: number;
  nightPause: boolean;
  mapConfig: MapConfig;
  antiBot?: AntiBotConfig;
}

const hashParams = new URLSearchParams(location.hash.slice(1));
const launch = hashParams.get("tgWebAppData");
export function adminHeaders(): Record<string, string> {
  return launch ? { "X-Telegram-Init-Data": launch } : {};
}

export function initialRoomCode(): string {
  const fromQuery = new URLSearchParams(location.search).get("room");
  if (fromQuery) return fromQuery.trim().toLowerCase();
  const startParam =
    hashParams.get("tgWebAppStartParam") ??
    new URLSearchParams(location.search).get("tgWebAppStartParam") ??
    "";
  if (startParam.startsWith("room_")) {
    return startParam.slice(5).trim().toLowerCase();
  }
  return "";
}

let activeRoom = "";
export function setActiveRoom(code: string) {
  activeRoom = code.trim().toLowerCase();
}
export function getActiveRoom(): string {
  return activeRoom;
}

function scopedPath(path: string): string {
  if (!activeRoom) return path;
  if (
    path.startsWith("/rooms") ||
    path.startsWith("/admin/") ||
    path.startsWith("/players/") ||
    path.startsWith("/maps/") ||
    path.startsWith("/me") ||
    path.startsWith("/auth/")
  ) {
    return path;
  }
  return `/rooms/${encodeURIComponent(activeRoom)}${path}`;
}

export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`/api/v1${scopedPath(path)}`, {
    ...init,
    headers: { ...init?.headers, ...adminHeaders() },
  });
  if (res.status === 401) {
    const body = await res.json().catch(() => ({ code: "login" }));
    throw new AuthRequired(body.code || "login");
  }
  if (!res.ok) {
    const error = await res.json().catch(() => ({ message: "Нет связи с сервером." }));
    if (res.status === 403 && error.code === "banned") {
      throw new BannedError(error.message || "Доступ к игре заблокирован администратором.");
    }
    throw new Error(error.message || "Ошибка запроса.");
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
  "/market/instant": Model["Order"];
  [key: `/market/orders/${number}/decision`]: Model["SettleOrderRequest"];
  "/market/contracts": Model["Contract"];
  [key: `/market/contracts/${number}/decision`]: Model["SettleContractRequest"];
  "/admin/actions": Model["AdminAction"];
  "/country/messages": Model["MessageRequest"];
  [key: `/country/messages/${number}/vote`]: Model["VoteRequest"];
  "/country/citizen-action": { kind: "work" | "festival" | "mobilize" };
  "/country/ready": Record<string, never>;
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
export class BannedError extends Error {}

export async function fetchMe(): Promise<MeProfile> {
  return request<MeProfile>("/me");
}

export async function updateNotifications(notifyDm: boolean): Promise<{ notifyDm: boolean }> {
  return request<{ notifyDm: boolean }>("/me/notifications", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ notifyDm }),
  });
}

export async function updatePrivacy(showUsername: boolean): Promise<{ showUsername: boolean }> {
  return request<{ showUsername: boolean }>("/me/privacy", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ showUsername }),
  });
}

export async function fetchTimelapse(): Promise<TimelapseData> {
  return request<TimelapseData>("/timelapse");
}

export async function fetchPlayerProfile(actorId: number): Promise<PlayerProfile> {
  return request<PlayerProfile>(`/players/${actorId}/profile`);
}

export function profileUrl(actorId: number): string {
  return `${location.origin}/?profile=${encodeURIComponent(String(actorId))}`;
}

export type ServerStats = {
  memoryAllocMb: number;
  memorySysMb: number;
  goroutines: number;
  uptimeSeconds: number;
  wsClients: number;
  dbSizeMb: number;
  roomsLobby: number;
  roomsRunning: number;
  roomsFinished: number;
  activeCountries: number;
  totalPlayers: number;
};

export type ShowcaseMapItem = {
  id: string;
  label: string;
  config: MapConfig;
  stats: MapStats;
  map: {
    provinces: Model["Province"][];
    borders: { a: number; b: number; river: boolean; bridge: boolean }[];
  };
};

export async function fetchShowcaseMaps(): Promise<{ items: ShowcaseMapItem[] }> {
  return request("/showcase-maps");
}

export async function fetchAdminRooms(): Promise<{
  totalPlayers: number;
  stats?: ServerStats;
  rooms: RoomSummary[];
}> {
  return request("/admin/rooms");
}

export async function fetchAdminPlayers(q = ""): Promise<{ items: AdminPlayer[] }> {
  const qs = q.trim() ? `?q=${encodeURIComponent(q.trim())}` : "";
  return request(`/admin/players${qs}`);
}

export async function banAdminPlayer(
  actor: number,
  banned: boolean,
  reason = "",
): Promise<{ ok: boolean; actor: number; banned: boolean }> {
  return request(`/admin/players/${actor}/ban`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ banned, reason }),
  });
}

export function exportRoomSaveUrl(code: string): string {
  return `/api/v1/rooms/${encodeURIComponent(code)}/export`;
}

export async function downloadRoomSave(code: string): Promise<void> {
  const res = await fetch(exportRoomSaveUrl(code), { headers: adminHeaders() });
  if (!res.ok) {
    const err = await res.json().catch(() => ({ message: `Ошибка экспорта (${res.status}).` }));
    throw new Error(err.message || `Ошибка экспорта (${res.status}).`);
  }
  const blob = await res.blob();
  const disp = res.headers.get("Content-Disposition") ?? "";
  const match = disp.match(/filename="([^"]+)"/);
  const filename = match?.[1] ?? `hegemony-${code}.hegemony.json`;
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 30000);
}

export async function importRoomSave(rawJson: string): Promise<{
  ok: boolean;
  code: string;
  status: string;
  name: string;
}> {
  return request("/rooms/import", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: rawJson,
  });
}

export async function fetchRooms(): Promise<{
  myRooms: RoomSummary[];
  publicRooms: RoomSummary[];
  maxActive: number;
}> {
  return request("/rooms");
}

export async function fetchRoomPreview(code: string): Promise<RoomSummary> {
  const res = await fetch(`/api/v1/rooms/by-code/${encodeURIComponent(code)}/preview`, {
    headers: adminHeaders(),
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({ message: "Комната не найдена." }));
    throw new Error(err.message);
  }
  return res.json();
}

export async function previewMap(
  config: MapConfig,
): Promise<{ config: MapConfig; stats: MapStats; map: WorldMap }> {
  return request("/maps/preview", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(config),
  });
}

export async function createRoom(payload: RoomConfigInput): Promise<{ code: string }> {
  return request("/rooms", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
}

export async function fetchRoomDetail(code: string): Promise<RoomDetail> {
  return request(`/rooms/${encodeURIComponent(code)}`);
}

export async function updateRoom(code: string, payload: Partial<RoomConfigInput>) {
  return request<{ ok: boolean; revision: number }>(`/rooms/${encodeURIComponent(code)}`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
}

export async function joinRoom(code: string) {
  return request<{ code: string; status: string }>(`/rooms/${encodeURIComponent(code)}/join`, {
    method: "POST",
  });
}

export async function leaveRoom(code: string) {
  return request<{ ok: boolean; deleted: boolean }>(`/rooms/${encodeURIComponent(code)}/leave`, {
    method: "POST",
  });
}

export async function kickRoomMember(code: string, actor: number) {
  return request<{ ok: boolean }>(`/rooms/${encodeURIComponent(code)}/kick`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ actor }),
  });
}

export async function startRoom(code: string) {
  return request<{ ok: boolean; code: string; status: string }>(
    `/rooms/${encodeURIComponent(code)}/start`,
    { method: "POST" },
  );
}

export async function deleteRoom(code: string) {
  return request<{ ok: boolean }>(`/rooms/${encodeURIComponent(code)}`, {
    method: "DELETE",
  });
}

export async function hostAction(
  code: string,
  payload: {
    action: "pause" | "resume" | "advance" | "finish" | "adjust" | "delete";
    expectedTick: number;
    countryId?: number;
    reason?: string;
    confirm?: string;
    gold?: number;
    food?: number;
    industry?: number;
  },
) {
  return request<{ id: number; tick: number }>(`/rooms/${encodeURIComponent(code)}/host-action`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "Idempotency-Key": crypto.randomUUID(),
    },
    body: JSON.stringify(payload),
  });
}

export function roomInviteUrl(code: string): string {
  return `${location.origin}/?room=${encodeURIComponent(code)}`;
}

export function formatTickInterval(minutes: number, nightPause: boolean): string {
  let base = "";
  if (minutes >= 60 && minutes % 60 === 0) {
    const h = minutes / 60;
    base = `${h} ч`;
  } else {
    base = `${minutes} мин`;
  }
  return nightPause ? `${base} · ночная пауза` : `${base} · 24/7`;
}

export async function readWorld(passive: boolean, tag: string) {
  const path = scopedPath(passive ? "/state?passive=true" : "/state");
  const res = await fetch(`/api/v1${path}`, {
    headers: { ...adminHeaders(), ...(passive && tag ? { "If-None-Match": tag } : {}) },
  });
  const epoch = Number(res.headers.get("X-Server-Time") || Date.now()) - performance.now();
  if (res.status === 304) return { epoch };
  if (res.status === 401) throw new AuthRequired((await res.json()).code);
  if (!res.ok) throw Error("Мир недоступен");
  return { epoch, state: (await res.json()) as State, tag: res.headers.get("ETag") ?? "" };
}
