// What the tests sign as the owner's phone does, and a relay that
// answers as garam's does for one approval.

import { fromBase64, toBase64 } from "@garam/remote-ts/bytes";
import { checkDevice, deviceId, type Device } from "@garam/remote-ts/device";
import { hashOf, input, sign, type Signed } from "@garam/remote-ts/document";
import {
  signKeyDocument,
  SUITE_AES,
  SUITE_CHACHA,
} from "@garam/remote-ts/key-document";
import { publicKey } from "@garam/remote-ts/keys";

export const NOW = 1_800_000_000_000;
export const ACCOUNT = "account-1";

/** A phone, which signs the entries of the tests' lists. */
export async function phone() {
  const generate = () =>
    crypto.subtle.generateKey({ name: "ECDSA", namedCurve: "P-256" }, false, [
      "sign",
      "verify",
    ]);
  const identity = await generate();
  const approval = await generate();
  const identityKey = await publicKey(identity);
  const id = await deviceId(identityKey);
  const x25519 = toBase64(crypto.getRandomValues(new Uint8Array(32)));
  const p256 = await publicKey(await generate());
  const device: Device = {
    approvalKey: { alg: "p256", key: await publicKey(approval) },
    identityKey,
    keyDocument: await signKeyDocument(
      {
        account: ACCOUNT,
        at: NOW,
        device: id,
        keys: [
          { key: x25519, number: 1, suites: [SUITE_CHACHA] },
          { key: p256, number: 2, suites: [SUITE_AES] },
        ],
        sequence: 1,
      },
      identity.privateKey,
    ),
    kind: "phone",
    name: "Phone",
    role: "viewer",
    suites: [SUITE_CHACHA, SUITE_AES],
  };
  await checkDevice(device, ACCOUNT);
  return {
    device,
    id,
    key: approval.privateKey,
    identity: identity.privateKey,
  };
}

export const hashed = (entry: Signed) =>
  hashOf("list-entry", fromBase64(entry.document));

export async function entry(
  by: Awaited<ReturnType<typeof phone>>,
  before: Signed[],
  change: { op: "add"; device: Device } | { op: "remove"; device: string },
) {
  const last = before.at(-1);
  return sign(
    "list-entry",
    {
      account: ACCOUNT,
      at: NOW,
      ...change,
      ...(last && { previous: await hashed(last) }),
      sequence: before.length + 1,
      signer: by.id,
      v: 1,
    },
    by.key,
  );
}

const random = (length: number) =>
  toBase64(crypto.getRandomValues(new Uint8Array(length)));

const read = (given: Signed) =>
  JSON.parse(new TextDecoder().decode(fromBase64(given.document))) as {
    device: Device;
  };

// Six digits of 8 bytes read as one number (spec 6.4).
function digits(bytes: Uint8Array): string {
  let n = 0;
  for (const byte of bytes) n = (n * 256 + byte) % 1_000_000;
  return String(n).padStart(6, "0");
}

/**
 * The relay with a phone behind it. An approval opens where the phone
 * begins one, the phone's offer answers the commitment, and the browser
 * is added once the phone confirms.
 */
export async function relay() {
  const by = await phone();
  const entries = [await entry(by, [], { op: "add", device: by.device })];
  const calls: string[] = [];
  const bodies: string[] = [];
  let behind = 0;
  // The listed device holds it after garam dropped the approval.
  let taken: Signed | undefined;
  let account = ACCOUNT;
  let session = "session-1";
  // The device each session claimed.
  const claims = new Map<string, string>();
  let open:
    | {
        approval: string;
        way: "qr" | "numbers";
        adds?: string;
        /** What the listed device's signed offer says it adds. */
        offers: string;
        endsAt: string;
        commitment?: string;
        listedOffer?: Signed;
        newOffer?: Signed;
        proof?: string;
      }
    | undefined;

  const offer = async (approval: string, way: "qr" | "numbers") =>
    sign(
      "approval-offer",
      {
        account: ACCOUNT,
        adds: open?.offers,
        approval,
        at: Date.now(),
        device: by.device,
        list: {
          hash: await hashed(entries.at(-1)!),
          id: await hashed(entries[0]),
          sequence: entries.length,
        },
        random: random(32),
        v: 1,
        way,
      },
      by.identity,
    );

  const numbers = async () => {
    const of = (given: Signed) =>
      hashOf("approval-offer", fromBase64(given.document));
    const n = fromBase64(
      await hashOf(
        "approval-numbers",
        fromBase64(await of(open!.newOffer!)),
        fromBase64(await of(open!.listedOffer!)),
      ),
    );
    return { first: digits(n.slice(0, 8)), second: digits(n.slice(8, 16)) };
  };

  async function fetch(path: string, init?: RequestInit) {
    const method = init?.method ?? "GET";
    calls.push(`${method} ${path}`);
    if (init?.body) bodies.push(init.body as string);
    // garam drops an approval as its time passes.
    if (open && Date.now() - behind >= Date.parse(open.endsAt)) {
      open = undefined;
    }
    const body = init?.body ? JSON.parse(init.body as string) : undefined;
    const route = path.split("?")[0].slice("/v1/me/remote".length);
    if (route === "") {
      return Response.json({
        account,
        session,
        device: claims.get(session),
        now: new Date(Date.now() - behind).toISOString(),
        list: {
          id: await hashed(entries[0]),
          hash: await hashed(entries.at(-1)!),
          sequence: entries.length,
        },
      });
    }
    if (route === "/approvals") {
      return open ? Response.json(open) : new Response(null, { status: 404 });
    }
    if (route.endsWith("/session")) {
      claims.set(session, route.split("/")[2]);
    } else if (route.endsWith("/parts/commitment")) {
      open!.commitment = body.value;
      open!.listedOffer = await offer(open!.approval, "numbers");
    } else if (route.endsWith("/parts/new-offer")) {
      const given = body.document as Signed;
      const hash = await hashOf("approval-commit", fromBase64(given.document));
      if (open!.way === "numbers" && hash !== open!.commitment) {
        return new Response(null, { status: 409 });
      }
      open!.newOffer = taken = given;
    } else if (route.startsWith("/approvals/")) {
      open = undefined;
    } else if (route === "/devices") {
      return Response.json({ devices: [] });
    } else if (route.endsWith("/entries")) {
      return Response.json({ entries });
    }
    return new Response(null, { status: 204 });
  }

  return {
    fetch,
    calls,
    bodies,
    /** garam's clock beside this one, in milliseconds. */
    skew(by: number) {
      behind = -by;
    },
    /** `adds` null is a listed device that says no kind. */
    begin(
      way: "qr" | "numbers" = "numbers",
      lasts = 120_000,
      adds: string | null = "browser",
      offers = "browser",
    ) {
      const endsAt = new Date(Date.now() - behind + lasts).toISOString();
      const approval = random(16);
      open = { approval, way, endsAt, offers, ...(adds && { adds }) };
    },
    numbers,
    /** Another tab's claim, for this session. */
    claim(device: string) {
      claims.set(session, device);
    },
    /** The phone scans the code, and gives its offer and its proof. */
    async scan(code: string) {
      const bytes = fromBase64(code.slice("RD1.".length));
      const secret = bytes.slice(17, 49);
      const listed = await offer(open!.approval, "qr");
      const of = async (given: Signed) =>
        fromBase64(await hashOf("approval-offer", fromBase64(given.document)));
      const key = await crypto.subtle.importKey(
        "raw",
        secret,
        { name: "HMAC", hash: "SHA-256" },
        false,
        ["sign"],
      );
      const proof = await crypto.subtle.sign(
        "HMAC",
        key,
        input("approval-qr", await of(open!.newOffer!), await of(listed)),
      );
      open!.listedOffer = listed;
      open!.proof = toBase64(new Uint8Array(proof));
    },
    /** The other device ends the approval. */
    cancel() {
      open = undefined;
    },
    signIn(as: { account?: string; session: string }) {
      account = as.account ?? account;
      session = as.session;
    },
    async beginAnew() {
      const other = await phone();
      entries.length = 0;
      entries.push(await entry(other, [], { op: "add", device: other.device }));
    },
    rollBack() {
      entries.pop();
    },
    async confirm() {
      const { device } = read(taken!);
      entries.push(await entry(by, entries, { op: "add", device }));
    },
    async remove() {
      const added = read(entries.at(-1)!).device as Device;
      const id = await deviceId(added.identityKey);
      entries.push(await entry(by, entries, { op: "remove", device: id }));
    },
  };
}
