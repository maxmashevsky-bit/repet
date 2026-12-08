import type { ExerciseInput } from "../../shared/api/catalog";

export type PendingExerciseCreate = {
  nonce: string;
  input: ExerciseInput;
  expectedRevision: number;
  signature: string;
};

// Keep the exact request until its response is received, including across edits
// made after an ambiguous network failure. The client ID is stable per draft.
export class ExerciseCreateOutbox {
  private readonly pending = new Map<string, PendingExerciseCreate>();

  begin(clientID: string, input: ExerciseInput, expectedRevision: number, signature: string): PendingExerciseCreate {
    const existing = this.pending.get(clientID);
    if (existing) return existing;
    const request = { nonce: clientID, input: structuredClone(input), expectedRevision, signature };
    this.pending.set(clientID, request);
    return request;
  }

  get(clientID: string) { return this.pending.get(clientID); }
  complete(clientID: string) { this.pending.delete(clientID); }
}
