// Dates as people write them where they are, such as "6 Sep 2021".

// dateText and timeText show a moment, in the reader's time zone.
export const dateText = (moment: string) => new Date(moment).toLocaleDateString(undefined, { dateStyle: "medium" });
export const timeText = (moment: string) => new Date(moment).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });

// A day, as a date field gives it ("2021-09-06"), is the same day everywhere.
export const dayText = (day: string) => new Date(day).toLocaleDateString(undefined, { dateStyle: "medium", timeZone: "UTC" });

const shift = (day: string, by: number) => new Date(Date.parse(day) + by * 24 * 60 * 60 * 1000).toISOString().slice(0, 10);
export const dayAfter = (day: string) => shift(day, 1);
export const dayBefore = (day: string) => shift(day, -1);
