import type { Message, MessageReferenceUpdate } from "../../shared/api/types";
export function mergeMessages(current:Message[],incoming:Message[],conversationID:string):Message[]{
 const byID=new Map<string,Message>();
 for(const item of [...current,...incoming])if(item.conversation_id===conversationID)byID.set(item.id,item);
 return [...byID.values()].sort((a,b)=>typeof a.sequence==="number"&&typeof b.sequence==="number"?a.sequence-b.sequence:Date.parse(a.created_at)-Date.parse(b.created_at)||a.id.localeCompare(b.id));
}

export function updateMessageReferences(messages: Message[], updates: MessageReferenceUpdate[] = []): Message[] {
  if (!updates.length) return messages;
  const byID = new Map(updates.map(update => [update.id, update.attachment]));
  let changed = false;
  const result = messages.map(message => {
    const attachment = byID.get(message.id);
    const previous = message.attachment;
    if (!attachment || previous?.kind === attachment.kind && previous.available === attachment.available &&
        previous.id === attachment.id && previous.title === attachment.title) return message;
    changed = true;
    return { ...message, attachment };
  });
  return changed ? result : messages;
}
