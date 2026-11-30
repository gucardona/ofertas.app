import { describe, expect, it } from "vitest";
import { since } from "./time";

const now = Date.parse("2026-11-30T12:00:00Z");
const ago = (ms: number) => new Date(now - ms).toISOString();

describe("since", () => {
  it.each([
    [10_000, "agora"],
    [12 * 60_000, "há 12 min"],
    [3 * 3_600_000, "há 3 h"],
    [2 * 86_400_000, "há 2 d"],
  ])("%d ms ago reads %s", (ms, text) => expect(since(ago(ms), now)).toBe(text));

  it("never says the future", () => {
    expect(since(ago(-5 * 60_000), now)).toBe("agora");
  });
});
