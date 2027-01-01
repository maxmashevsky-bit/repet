export function ContactAvatar({ name, className = "" }: { name: string; className?: string }) {
  const initials = name.trim().split(/\s+/u).slice(0, 2).map(word => Array.from(word)[0] ?? "").join("");
  return <span aria-hidden="true" className={`chat-avatar ${className}`}>{initials.toLocaleUpperCase("ru")}</span>;
}
