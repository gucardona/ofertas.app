import { describe, expect, it } from "vitest";
import { safeUrl } from "./url";

describe("safeUrl", () => {
  it("keeps http and https addresses", () => {
    expect(safeUrl("https://example.com/rtx?a=1")).toBe("https://example.com/rtx?a=1");
    expect(safeUrl("http://example.com")).toBe("http://example.com");
  });

  it("refuses every other scheme", () => {
    expect(safeUrl("javascript:alert(1)")).toBeUndefined();
    expect(safeUrl("JaVaScRiPt:alert(1)")).toBeUndefined();
    expect(safeUrl("data:text/html,<script>1</script>")).toBeUndefined();
    expect(safeUrl("file:///etc/passwd")).toBeUndefined();
    expect(safeUrl("mailto:a@b.c")).toBeUndefined();
  });

  it("refuses what is not an absolute address", () => {
    expect(safeUrl("")).toBeUndefined();
    expect(safeUrl(null)).toBeUndefined();
    expect(safeUrl(undefined)).toBeUndefined();
    expect(safeUrl("/relative/path")).toBeUndefined();
    expect(safeUrl("not a url")).toBeUndefined();
  });

  it("is not fooled by leading whitespace in front of a script scheme", () => {
    expect(safeUrl("  javascript:alert(1)")).toBeUndefined();
  });
});
