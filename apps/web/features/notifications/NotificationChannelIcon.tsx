import type { NotificationChannel } from "../../shared/api/notification-channels";

export function NotificationChannelIcon({ channel }: { channel: NotificationChannel }) {
  return <span className={`notification-channel-icon ${channel}`} aria-hidden="true">
    <svg viewBox="0 0 24 24" width="20" height="20" fill="currentColor">
      {channel === "telegram"
        ? <path d="M21.5 4.6 3.6 11.5c-.9.4-.9 1 .1 1.3l4.5 1.4 1.7 5.1c.1.4.2.5.5.5.2 0 .4-.1.6-.3l2.4-2.3 4.8 3.6c.7.4 1.1.2 1.3-.6l3-14.1c.2-.9-.3-1.8-1-1.5ZM9 13.9l10.2-6.4c.4-.3.8-.2.5.1l-8.4 7.6-.4 3.1L9 13.9Z" />
        : <path d="M12.8 18.8c-6.4 0-10.1-4.4-10.3-11.6h3.2c.1 5.2 2.5 7.4 4.4 7.9V7.2h3v4.5c1.8-.2 3.7-2.2 4.3-4.5h3c-.5 2.7-2.4 4.8-3.8 5.6 1.4.6 3.6 2.4 4.5 6h-3.3c-.7-2.3-2.4-4-4.7-4.2v4.2h-.3Z" />}
    </svg>
  </span>;
}
