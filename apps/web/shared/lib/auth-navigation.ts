import type { User } from "../api/types";

export const dashboardPath = "/dashboard";
export const tutorInvitationPath = "/tutor-invite";
export const tutorInvitationTelegramPath = `${tutorInvitationPath}?source=telegram`;

export function isTutorInvitationDestination(value: string | null): boolean {
  return value === tutorInvitationPath || value === tutorInvitationTelegramPath;
}

export function internalReturnTo(value: string | null): string {
  if (!value || !value.startsWith("/") || value.startsWith("//") || /[\u0000-\u001f\u007f\\]/.test(value)) return dashboardPath;
  try {
    const url = new URL(value, "https://repet.invalid");
    if (url.origin !== "https://repet.invalid" || !url.pathname.startsWith("/") || url.pathname.startsWith("//")) return dashboardPath;
    if (url.pathname === tutorInvitationPath) return url.searchParams.get("source") === "telegram" ? tutorInvitationTelegramPath : tutorInvitationPath;
    return (url.pathname === "/" ? dashboardPath : url.pathname) + url.search + url.hash;
  } catch {
    return dashboardPath;
  }
}

export function authHref(page: "/login" | "/register", returnTo: string | null): string {
  const path = internalReturnTo(returnTo);
  return path === dashboardPath ? page : page + "?" + new URLSearchParams({ returnTo: path });
}

function verificationDestination(value: string | null): string {
  const path = internalReturnTo(value);
  // Only retain destinations in the workspace or its invitation flows.
  // Auth pages may contain password reset or email confirmation tokens.
  const pathname = new URL(path, "https://repet.invalid").pathname;
  return pathname === dashboardPath || pathname === tutorInvitationPath || /^\/(?:invite|family-invite|family|calendar|messages|settings|tasks|teaching)(?:\/|$)/.test(pathname) ? path : dashboardPath;
}

const storageKey = (userID: string) => "repet:verification-return:" + userID;
const lifetime = 60 * 60 * 1000;
const isInvitation = (path: string) => isTutorInvitationDestination(path) || /^\/(?:invite\/|family-invite(?:[?#]|$))/.test(path);

export function rememberVerificationReturn(userID: string, returnTo: string): boolean {
  const path = verificationDestination(returnTo);
  if (path === dashboardPath) return true;
  try {
    // Opening the workspace in another tab must not replace a pending invitation.
    if (!isInvitation(path) && isInvitation(storedVerificationReturn(userID))) return true;
    window.localStorage.setItem(storageKey(userID), JSON.stringify({ path, expires: Date.now() + lifetime }));
    return true;
  } catch {
    return false;
  }
}

export function verificationHref(userID: string, returnTo: string | null, emailSent?: boolean): string {
  const path = verificationDestination(returnTo);
  const params = new URLSearchParams();
  if (emailSent !== undefined) params.set("sent", emailSent ? "1" : "0");
  if (!rememberVerificationReturn(userID, path)) {
    // With storage disabled the originating tab can still finish this flow.
    params.set("returnTo", path);
    params.set("account", userID);
  }
  return params.size ? "/verify-email?" + params : "/verify-email";
}

export function verificationReturn(userID: string, params: Pick<URLSearchParams, "get">): string {
  if (params.get("account") === userID) {
    const path = verificationDestination(params.get("returnTo"));
    if (path !== dashboardPath) return path;
  }
  return storedVerificationReturn(userID);
}

function storedVerificationReturn(userID: string): string {
  try {
    const key = storageKey(userID);
    const raw = window.localStorage.getItem(key);
    if (!raw) return dashboardPath;
    const entry = JSON.parse(raw);
    const now = Date.now();
    if (entry && Number.isFinite(entry.expires) && entry.expires > now && entry.expires <= now + lifetime && typeof entry.path === "string") {
      return verificationDestination(entry.path);
    }
  } catch { /* Discard an unreadable entry. */ }
  clearVerificationReturn(userID);
  return dashboardPath;
}

export function clearVerificationReturn(userID: string) {
  try { window.localStorage.removeItem(storageKey(userID)); } catch { /* Storage can be unavailable on this device. */ }
}

export function afterAuthentication(user: User, returnTo: string | null, emailSent?: boolean): string {
  if (user.email_verification_required && !user.email_verified) return verificationHref(user.id, returnTo, emailSent);
  if (user.mfa_setup_required) return mfaSetupHref(returnTo);
  return internalReturnTo(returnTo);
}

export function mfaSetupHref(returnTo: string | null): string {
  const path = verificationDestination(returnTo);
  return path === dashboardPath ? "/setup-mfa" : "/setup-mfa?" + new URLSearchParams({ returnTo: path });
}
