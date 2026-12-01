import { render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { api } from "../api";
import { ReconciliationStatus } from "./ResourceOperations";
import { formatPreciseDate } from "./ui";

it.each([
  { skipped: 4, oldest_pending: "2026-12-01T09:02:03Z" },
  { skipped: 0, oldest_pending: null },
])("reports accounts waiting for the next reconciliation ($skipped)", async (pending) => {
  vi.spyOn(api, "get").mockResolvedValue({
    last_success: "2026-12-01T09:03:02Z", last_failure: null, changed: 2, last_error: "", ...pending,
  });
  render(<ReconciliationStatus />);
  const count = await screen.findByText("待补算账号");
  expect(count.nextElementSibling?.textContent).toBe(String(pending.skipped));
  if (pending.oldest_pending) {
    expect(screen.getByText("最早等待补算").nextElementSibling?.textContent).toBe(formatPreciseDate(pending.oldest_pending));
  } else {
    expect(screen.queryByText("最早等待补算")).toBeNull();
  }
});
