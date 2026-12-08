export type TelegramOnboardingIntent = "student" | "guardian" | "tutor";

export const telegramOnboardingRoles = {
  student: "Ученик",
  guardian: "Родитель",
  tutor: "Преподаватель",
} satisfies Record<TelegramOnboardingIntent, string>;

export function parseTelegramOnboardingIntent(channel: unknown, intent: unknown): TelegramOnboardingIntent | undefined {
  if (channel === "telegram" && (intent === "student" || intent === "guardian" || intent === "tutor")) return intent;
}

export function telegramOnboardingPath(intent: TelegramOnboardingIntent): string {
  return `/settings?channel=telegram&intent=${intent}#telegram`;
}

export function telegramOnboardingIntentFromPath(value: string | null): TelegramOnboardingIntent | undefined {
  if (value !== null) {
    try {
      const site = "https://repet.invalid";
      const url = new URL(value, site);
      if (!value.startsWith("/") || value.startsWith("//") || /[\u0000-\u001f\u007f\\]/.test(value) ||
          url.origin !== site || url.pathname !== "/settings" || url.searchParams.getAll("channel").length !== 1 ||
          url.searchParams.getAll("intent").length !== 1) return undefined;
      return parseTelegramOnboardingIntent(url.searchParams.get("channel"), url.searchParams.get("intent"));
    } catch { return undefined; }
  }
}

export function telegramInvitationHref(link: string, origin: string, intent: TelegramOnboardingIntent): string | undefined {
  try {
    const url = new URL(link.trim(), origin);
    if (url.origin !== origin || url.username || url.password) return undefined;
    if (intent === "student") {
      if (/^\/invite\/[A-Za-z0-9_-]{32,128}$/.test(url.pathname) && !url.hash) return `${url.pathname}?source=telegram`;
      return undefined;
    }
    const page = intent === "guardian" ? "/family-invite" : "/tutor-invite";
    if (url.pathname === page && /^#token=[A-Za-z0-9_-]{43}$/.test(url.hash)) return `${page}?source=telegram${url.hash}`;
  } catch { return undefined; }
}
