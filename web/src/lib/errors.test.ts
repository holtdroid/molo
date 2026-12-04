import { describe, expect, test } from "bun:test"
import { ApiError } from "@/api/api"
import { apiMessage, errorMessage, noSlotMessage } from "./errors"

describe("apiMessage", () => {
  test.each([
    ["no slot", 409, { detail: "devices: no free slot on the provider" }, noSlotMessage()],
    ["not running", 409, { detail: "devices: the device is not running" }, "The device is asleep. Wake it first."],
    [
      "unsupported",
      501,
      { detail: "devices: the provider keeps no persistent devices" },
      "The device provider on this server can't keep devices. Point provider.url at molo provider.",
    ],
    ["wrong password", 401, { title: "Unauthorized", detail: "owner: wrong password" }, "Wrong password."],
    [
      "expired link",
      410,
      { detail: "owner: this link has expired or was already used" },
      "This link has expired or was already used.",
    ],
    [
      "invalid device",
      422,
      { detail: "devices: invalid device: a name has 1 to 64 characters" },
      "A name has 1 to 64 characters.",
    ],
    [
      "validation",
      422,
      { detail: "validation failed", errors: [{ message: "expected length >= 1", location: "body.name" }] },
      "Name: expected length >= 1.",
    ],
    ["bare 404", 404, { title: "Not Found", detail: "Not Found" }, "It isn't there any more."],
    [
      "provider down",
      500,
      { detail: "unexpected error occurred" },
      "The server hit an error. Check that molo provider is running and look at the server's logs.",
    ],
    [
      "html from a proxy",
      502,
      "<html><body>Bad Gateway</body></html>",
      "The server can't reach the device right now. Try again in a moment.",
    ],
    ["json text", 400, '{"oops":true}', "The server didn't understand the request."],
    ["plain text", 409, "device agent unavailable", "Device agent unavailable."],
    ["no body", 418, undefined, "The server answered 418."],
    ["network", 0, undefined, "Can't reach the server. Check your connection and try again."],
    [
      "disk full",
      507,
      { detail: "not enough free disk space" },
      "The server is running out of disk space for snapshots. Delete old snapshots or free space on the host, then try again.",
    ],
  ] as const)("%s", (_, status, body, want) => expect(apiMessage(status, body)).toBe(want))
})

describe("noSlotMessage", () => {
  test.each([
    [undefined, "All slots are busy — put a device to sleep or raise MOLO_SLOTS."],
    [1, "All 1 slot is busy — put a device to sleep or raise MOLO_SLOTS."],
    [4, "All 4 slots are busy — put a device to sleep or raise MOLO_SLOTS."],
  ])("%p", (n, want) => expect(noSlotMessage(n)).toBe(want))
})

describe("errorMessage", () => {
  test.each([
    ["api error", new ApiError(404, "Gone."), undefined, "Gone."],
    ["no slot with a count", new ApiError(409, noSlotMessage()), 2, noSlotMessage(2)],
    ["no slot without a count", new ApiError(409, noSlotMessage()), undefined, noSlotMessage()],
    [
      "passkey cancelled",
      new DOMException("x", "NotAllowedError"),
      undefined,
      "The passkey prompt was closed or timed out.",
    ],
    [
      "network",
      new TypeError("Failed to fetch"),
      undefined,
      "Can't reach the server. Check your connection and try again.",
    ],
    ["plain error", new Error("rotate failed: 502"), undefined, "Rotate failed: 502."],
    ["anything else", "nope", undefined, "Something went wrong. Try again."],
  ])("%s", (_, e, slots, want) => expect(errorMessage(e, slots)).toBe(want))
})
