import { describe, expect, it } from "vitest";
import { nameWords } from "./terms";

describe("nameWords", () => {
  it("proposes each word of the name once", () => {
    expect(nameWords("RTX 4070 Super")).toEqual(["RTX", "4070", "Super"]);
    expect(nameWords("ssd ssd nvme")).toEqual(["ssd", "nvme"]);
  });

  it("skips connectors and one-letter words", () => {
    expect(nameWords("Cadeira de escritório e mesa")).toEqual(["Cadeira", "escritório", "mesa"]);
  });

  it("is empty for a blank name", () => {
    expect(nameWords("   ")).toEqual([]);
  });
});
