import {
  GaramApiError,
  GaramContractError,
  GaramUnreachableError,
} from "@/lib/garam";

/**
 * Logs a read that failed where the page goes on without it. What the
 * platform answered is left out, its refusal's sentence and a contract
 * error's cause included, since either may repeat what somebody wrote.
 */
export function logReadFailure(error: unknown): void {
  if (error instanceof GaramApiError) {
    console.error(`a read failed: ${error.status} ${error.kind}`);
  } else if (
    error instanceof GaramContractError ||
    error instanceof GaramUnreachableError
  ) {
    // Their own sentences, which name the route alone.
    console.error(`a read failed: ${error.message}`);
  } else {
    console.error("a read failed:", error);
  }
}
