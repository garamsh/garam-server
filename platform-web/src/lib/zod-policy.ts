import { config } from "zod";

// zod asks once whether it may turn a string into code, to read objects
// faster. The policy refuses that and the browser writes the refusal to
// its console. Told not to, zod does not ask. It reads this as each shape
// is made, so this is imported before anything that makes one.
config({ jitless: true });
