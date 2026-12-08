import { request } from "./client";

export type NotificationChannel = "telegram" | "vk";

export const notificationChannelNames = { telegram: "Telegram", vk: "ВК" } as const;

export type NotificationPreferences = {
  assignments: boolean;
  reviews: boolean;
  lessons: boolean;
};

export type NotificationChannelSettings = {
  enabled: boolean;
  connection: { available: boolean; connected_at: string } | null;
  request: {
    id: string;
    status: "pending" | "reserved" | "expired";
    expires_at: string;
    display_name?: string;
  } | null;
  preferences: NotificationPreferences;
  start_url?: string;
};

function channelApi(channel: NotificationChannel) {
  const settingsPath = `/api/v1/me/${channel}`;
  const linkPath = `${settingsPath}/link`;

  return {
    settings: (signal?: AbortSignal) => request<NotificationChannelSettings>(settingsPath, { signal }),
    start: () => request<NotificationChannelSettings>(linkPath, { method: "POST" }),
    confirm: (id: string) => request<NotificationChannelSettings>(`${linkPath}/${encodeURIComponent(id)}/confirm`, { method: "POST" }),
    cancel: (id: string) => request<NotificationChannelSettings>(`${linkPath}/${encodeURIComponent(id)}`, { method: "DELETE" }),
    disconnect: () => request<NotificationChannelSettings>(settingsPath, { method: "DELETE" }),
    savePreferences: (preferences: NotificationPreferences) => request<NotificationChannelSettings>(`${settingsPath}/preferences`, {
      method: "PUT",
      body: JSON.stringify(preferences)
    })
  };
}

export const notificationChannelApi = {
  telegram: channelApi("telegram"),
  vk: channelApi("vk")
};
