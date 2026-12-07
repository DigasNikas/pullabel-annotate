import { createContext, useContext } from "react";
import type { User } from "./api";
import type { Config } from "./config";

export type SessionValue = { user: User; cfg: Config };

export const SessionContext = createContext<SessionValue | null>(null);

export function useSession(): SessionValue {
  const s = useContext(SessionContext);
  if (!s) throw new Error("useSession outside a signed-in page");
  return s;
}
