export function sampleAll<T>(xs: T[]): T[] {
  return [...xs];
}

// sampleRandom picks min(n, xs.length) distinct items (partial Fisher–Yates).
export function sampleRandom<T>(xs: T[], n: number, rand: () => number = Math.random): T[] {
  const a = [...xs];
  const k = Math.max(0, Math.min(n, a.length));
  for (let i = 0; i < k; i++) {
    const j = i + Math.floor(rand() * (a.length - i));
    [a[i], a[j]] = [a[j], a[i]];
  }
  return a.slice(0, k);
}
