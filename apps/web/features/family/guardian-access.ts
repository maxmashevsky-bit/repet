import { familyApi } from "../../shared/api/family";
import { parseGuardianLinks } from "./model";

export async function guardianChildren(accountID: string, signal: AbortSignal, firstOnly = false) {
  const children = new Map<string, string>();
  for (let offset = 0; !signal.aborted;) {
    const page = parseGuardianLinks(await familyApi.links(offset, signal));
    for (const link of page.items) {
      if (link.status === "active" && link.guardian_id === accountID) {
        children.set(link.student_id, link.student_name);
        if (firstOnly) return children;
      }
    }
    offset += page.items.length;
    if (page.items.length === 0 || offset >= page.total) break;
  }
  return children;
}
