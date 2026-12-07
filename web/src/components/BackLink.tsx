import type { ReactNode } from "react";
import { Link } from "react-router-dom";

// BackLink sits above a page's title and leads one step up: to the datasets,
// or from your labels back to labeling.
export function BackLink({ to = "/", children = "Datasets" }: { to?: string; children?: ReactNode }) {
  return (
    <Link to={to} className="back">
      ← {children}
    </Link>
  );
}
