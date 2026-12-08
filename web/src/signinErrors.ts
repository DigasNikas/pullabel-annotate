import { ApiError, Unauthenticated } from "./api";

// explainSignInError turns a failed sign-in into a sentence for people.
export function explainSignInError(err: unknown, forge: string = "gitlab"): string {
  const name = forge === "github" ? "GitHub" : "GitLab";
  if (err instanceof Unauthenticated) return `${name} didn't accept that token. Check it hasn't expired or been revoked.`;
  if (err instanceof ApiError && err.status === 403) {
    switch (err.code) {
      case "token_scope":
        return forge === "github"
          ? "That's a classic token, which can't read private repositories without write access too. Create a fine-grained token with read-only access."
          : "That token can do more than read. Create one with only the read_api scope.";
      case "token_login_disabled":
        return "Token sign-in is turned off on this server.";
      case "not_allowed":
        return forge === "github"
          ? "Your GitHub account isn't in an organization or team allowed to use this Pullabel."
          : "Your GitLab account isn't in a group allowed to use this Pullabel.";
    }
  }
  if (err instanceof ApiError && err.code === "sign_in_refused") return `${name} refused the sign-in, often because it took too long. Try again.`;
  if (err instanceof ApiError && err.code === "forge_unavailable")
    return `${name} didn't answer as expected. Try again in a moment; if it keeps failing, the Pullabel server log says why.`;
  return err instanceof Error ? err.message : String(err);
}
