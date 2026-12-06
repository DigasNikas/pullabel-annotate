import { ApiError, Unauthenticated } from "./api";

// explainSignInError turns a failed sign-in into a sentence for people.
export function explainSignInError(err: unknown): string {
  if (err instanceof Unauthenticated) return "GitLab didn't accept that token. Check it hasn't expired or been revoked.";
  if (err instanceof ApiError && err.status === 403) {
    switch (err.code) {
      case "token_scope":
        return "That token can do more than read. Create one with only the read_api scope.";
      case "token_login_disabled":
        return "Token sign-in is turned off on this server.";
      case "not_allowed":
        return "Your GitLab account isn't in a group allowed to use this Pullabel.";
    }
  }
  if (err instanceof ApiError && err.code === "forge_unavailable") return "GitLab didn't answer as expected. Try again in a moment; if it keeps failing, the Pullabel server log says why.";
  return err instanceof Error ? err.message : String(err);
}
