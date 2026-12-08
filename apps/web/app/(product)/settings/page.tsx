import { SettingsPage } from "../../../features/settings/SettingsPage";
import { parseTelegramOnboardingIntent } from "../../../shared/lib/telegram-onboarding";

export default async function Page({ searchParams }: {
  searchParams: Promise<{ channel?: string | string[]; intent?: string | string[] }>;
}) {
  const { channel, intent } = await searchParams;
  return <SettingsPage telegramIntent={parseTelegramOnboardingIntent(channel, intent)} />;
}

