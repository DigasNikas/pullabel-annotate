import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { getMR, ForgeError, type MergedMR } from "./forge";
import { useLoad, useMRDetails } from "./hooks";

vi.mock("./forge", async (orig) => ({ ...(await orig<typeof import("./forge")>()), getMR: vi.fn() }));
afterEach(() => vi.resetAllMocks());

test("useLoad gives the data, or the error, and reloads when its inputs change", async () => {
  const load = vi.fn(async (id: string) => {
    if (id === "bad") throw new Error("nope");
    return `data ${id}`;
  });
  const { result, rerender } = renderHook(({ id }) => useLoad(() => load(id), [id]), { initialProps: { id: "a" } });
  expect(result.current.data).toBeUndefined();
  await waitFor(() => expect(result.current.data).toBe("data a"));
  rerender({ id: "bad" });
  await waitFor(() => expect(result.current.error).toBe("Error: nope"));
  rerender({ id: "b" });
  await waitFor(() => expect(result.current.data).toBe("data b"));
  expect(result.current.error).toBeNull();
  act(() => result.current.setData(() => "changed here"));
  expect(result.current.data).toBe("changed here");
});

test("useLoad puts an error in the words it's given", async () => {
  const fail = async () => {
    throw new Error("nope");
  };
  const { result } = renderHook(() => useLoad(fail, [], (e) => `because: ${(e as Error).message}`));
  await waitFor(() => expect(result.current.error).toBe("because: nope"));
});

test("useLoad drops an answer that comes back after its inputs changed", async () => {
  let release!: (v: string) => void;
  const slow = new Promise<string>((r) => (release = r));
  const { result, rerender } = renderHook(({ id }) => useLoad(() => (id === "slow" ? slow : Promise.resolve(id)), [id]), {
    initialProps: { id: "slow" },
  });
  rerender({ id: "fast" });
  await waitFor(() => expect(result.current.data).toBe("fast"));
  await act(async () => release("slow"));
  expect(result.current.data).toBe("fast");
});

const mr = (iid: number) => ({ project_id: 42, iid, title: `T${iid}` }) as MergedMR;

test("useMRDetails reads each MR once, a few at a time, and marks the ones that can't be opened", async () => {
  vi.mocked(getMR).mockImplementation(async (_p, iid) => {
    if (iid === 3) throw new ForgeError(404);
    return mr(iid);
  });
  const refs = (iids: number[]) => iids.map((mr_iid) => ({ project_id: 42, mr_iid }));
  const { result, rerender } = renderHook(({ list }) => useMRDetails(list), { initialProps: { list: refs([1, 2, 3]) } });
  await waitFor(() => expect(Object.keys(result.current)).toHaveLength(3));
  expect((result.current["42/1"] as MergedMR).title).toBe("T1");
  expect(result.current["42/3"]).toBe("noaccess");
  rerender({ list: refs([2, 4]) });
  await waitFor(() => expect(result.current["42/4"]).toBeTruthy());
  expect(getMR).toHaveBeenCalledTimes(4); // 2 wasn't read again
});
