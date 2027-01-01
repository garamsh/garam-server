import type { components } from "@garam/platform-sdk-ts/api";

// As a server sends them: a later one may answer a word this release of
// the contract does not list.
type EmailRecord = Omit<
  components["schemas"]["EmailRecord"],
  "purpose" | "found"
> & { purpose?: string; found?: string };
type EmailDomain = Omit<
  components["schemas"]["EmailDomain"],
  "state" | "blockedBy" | "records"
> & { state: string; blockedBy?: string; records?: EmailRecord[] };

const AT = "agents.seum.example";

/** The record that proves who owns the domain. */
export const proofRecord: EmailRecord = {
  type: "TXT",
  name: `_garam.${AT}`,
  value: "garam-domain=one",
  purpose: "proof",
};

/** The record mail to the domain follows. */
export const receivingRecord: EmailRecord = {
  type: "MX",
  name: AT,
  value: "inbound.mail.example",
  priority: 10,
  purpose: "receiving",
};

/** A record mail from the domain is signed by. */
export const signingRecord: EmailRecord = {
  type: "CNAME",
  name: `key._domainkey.${AT}`,
  value: "key.sign.example",
  purpose: "signing",
};

/** A domain waiting for its three records, none of them looked at. */
export const mailDomain = (more: Partial<EmailDomain> = {}): EmailDomain => ({
  id: "d-1",
  name: AT,
  state: "pending",
  receives: true,
  records: [proofRecord, receivingRecord, signingRecord],
  ...more,
});

/** `records` as garam found each of them. */
export const foundAs = (
  found: string,
  ...records: EmailRecord[]
): EmailRecord[] => records.map((one) => ({ ...one, found }));
