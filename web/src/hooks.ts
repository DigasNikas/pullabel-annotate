import { useEffect, useState, type DependencyList } from "react";
import { getMR, type MergedMR } from "./forge";
import { forgeLookups } from "./limit";

// useLoad runs load when the component mounts and whenever deps change, and
// gives back its result or its error, in the words of explain. An answer that
// arrives after deps changed, or after the component left, is dropped. setData
// lets the page change the loaded data after an edit without loading it again.
export function useLoad<T>(load: () => Promise<T>, deps: DependencyList, explain: (error: unknown) => string = String) {
  const [state, setState] = useState<{ data?: T; error: string | null }>({ error: null });
  // The caller's deps decide when to load again, as with useEffect; the rule
  // can't see through a deps parameter.
  /* eslint-disable react-hooks/exhaustive-deps */
  useEffect(() => {
    let current = true;
    setState((s) => (s.error ? { data: s.data, error: null } : s));
    load().then(
      (data) => current && setState({ data, error: null }),
      (e) => current && setState((s) => ({ data: s.data, error: explain(e) })),
    );
    return () => {
      current = false;
    };
  }, deps);
  /* eslint-enable react-hooks/exhaustive-deps */
  const setData = (change: (old: T | undefined) => T | undefined) => setState((s) => ({ ...s, data: change(s.data) }));
  return { data: state.data, error: state.error, setData };
}

type MRRef = { project_id: number; mr_iid: number };
export type MRDetails = Record<string, MergedMR | "noaccess">;
export const mrKey = (r: MRRef) => `${r.project_id}/${r.mr_iid}`;

// useMRDetails reads MRs from the forge, in the browser, for the refs on
// screen: each one once, four requests at a time across the app. An MR the
// rater can't open is "noaccess".
export function useMRDetails(refs: MRRef[]): MRDetails {
  const [details, setDetails] = useState<MRDetails>({});
  const keys = refs.map(mrKey).join(",");
  useEffect(() => {
    let current = true;
    for (const r of refs) {
      if (details[mrKey(r)]) continue;
      forgeLookups(() => (current ? getMR(r.project_id, r.mr_iid) : Promise.resolve(null))).then(
        (m) => m && current && setDetails((d) => ({ ...d, [mrKey(r)]: m })),
        () => current && setDetails((d) => ({ ...d, [mrKey(r)]: "noaccess" })),
      );
    }
    return () => {
      current = false;
    };
    // Only the set of refs matters, not the array's identity.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [keys]);
  return details;
}
