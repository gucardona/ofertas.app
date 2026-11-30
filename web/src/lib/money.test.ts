import { describe, expect, it } from "vitest";
import { formatCents, formatReais, parseReais } from "./money";

describe("formatCents", () => {
  it("writes reais with the pt-BR separators", () => {
    expect(formatCents(123456)).toBe("R$ 1.234,56");
    expect(formatCents(99)).toBe("R$ 0,99");
  });
});

describe("formatReais", () => {
  it("drops the cents when the amount is whole", () => {
    expect(formatReais(600000)).toBe("R$ 6.000");
    expect(formatReais(599990)).toBe("R$ 5.999,90");
  });
});

describe("parseReais", () => {
  it.each([
    ["6000", 600000],
    ["6.000", 600000],
    ["6.000,50", 600050],
    ["R$ 1.234,56", 123456],
    ["12,5", 1250],
    ["12.50", 1250],
    ["  99 ", 9900],
  ])("reads %s as %d cents", (text, cents) => expect(parseReais(text)).toBe(cents));

  it("reads an empty field as no value", () => {
    expect(parseReais("  ")).toBeNull();
  });

  it.each(["abc", "1,2,3", "-5", "0"])("refuses %s", (text) => expect(parseReais(text)).toBe("invalid"));
});
