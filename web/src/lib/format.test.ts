import { describe, expect, it } from "vitest";

import { canRetry, canWrite, formatDate, formatPercent, isAdmin, pageCount, parseEventTypes, prettyJson, toRfc3339 } from "./format";

describe("parseEventTypes", () => {
  it("splits on commas, semicolons and whitespace and removes duplicates", () => {
    expect(parseEventTypes("order.paid, order.refunded  order.paid;invoice.created\n")).toEqual([
      "order.paid",
      "order.refunded",
      "invoice.created",
    ]);
  });
  it("returns an empty list for blank input", () => {
    expect(parseEventTypes("  , ; ")).toEqual([]);
  });
});

describe("formatPercent", () => {
  it("shows a dash when there were no attempts", () => {
    expect(formatPercent(null)).toBe("—");
    expect(formatPercent(undefined)).toBe("—");
  });
  it("rounds to one decimal place", () => {
    expect(formatPercent(0.75)).toBe("75%");
    expect(formatPercent(0.12345)).toBe("12.3%");
    expect(formatPercent(0)).toBe("0%");
    expect(formatPercent(1)).toBe("100%");
  });
});

describe("dates", () => {
  it("handles missing and invalid dates", () => {
    expect(formatDate(null)).toBe("—");
    expect(formatDate("not a date")).toBe("—");
    expect(formatDate("2026-01-02T03:04:05Z")).not.toBe("—");
  });
  it("converts a datetime-local value to RFC 3339", () => {
    expect(toRfc3339("")).toBeUndefined();
    expect(toRfc3339("garbage")).toBeUndefined();
    expect(toRfc3339("2026-01-02T03:04")).toMatch(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$/);
  });
});

describe("permissions", () => {
  it("allows writing for operator and admin only", () => {
    expect(canWrite("admin")).toBe(true);
    expect(canWrite("operator")).toBe(true);
    expect(canWrite("viewer")).toBe(false);
    expect(canWrite(undefined)).toBe(false);
  });
  it("recognises administrators", () => {
    expect(isAdmin("admin")).toBe(true);
    expect(isAdmin("operator")).toBe(false);
  });
  it("allows a manual retry only for failed and dead deliveries", () => {
    expect(canRetry("failed")).toBe(true);
    expect(canRetry("dead")).toBe(true);
    for (const status of ["pending", "delivering", "delivered"] as const) {
      expect(canRetry(status)).toBe(false);
    }
  });
});

describe("misc", () => {
  it("counts pages", () => {
    expect(pageCount(0, 20)).toBe(1);
    expect(pageCount(20, 20)).toBe(1);
    expect(pageCount(21, 20)).toBe(2);
    expect(pageCount(5, 0)).toBe(5);
  });
  it("pretty prints JSON", () => {
    expect(prettyJson({ a: 1 })).toBe('{\n  "a": 1\n}');
    expect(prettyJson(undefined)).toBe("null");
  });
});
