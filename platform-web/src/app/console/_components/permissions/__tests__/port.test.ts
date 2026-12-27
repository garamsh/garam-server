import { beforeEach, describe, expect, it, vi } from "vitest";

const actions = vi.hoisted(() => ({
  renameRule: vi.fn(),
  saveRuleVersion: vi.fn(),
}));

vi.mock("@/features/orgs/actions", () => actions);

const { ruleWrites } = await import("../port");

const before = { name: "Rule", text: "old" };
const edit = (name: string, text: string) =>
  ruleWrites.edit("acme", "p-1", before, { name, effect: "allow", text });

beforeEach(() => {
  vi.clearAllMocks();
  actions.renameRule.mockResolvedValue({ ok: true, data: null });
  actions.saveRuleVersion.mockResolvedValue({ ok: true, data: null });
});

describe("saving an edit of a rule", () => {
  it("renames without storing a version where only the name changed", async () => {
    await edit("New", "old");
    expect(actions.renameRule).toHaveBeenCalledWith("acme", "p-1", "New");
    expect(actions.saveRuleVersion).not.toHaveBeenCalled();
  });

  it("stores a version without renaming where only the text changed", async () => {
    await edit("Rule", "new");
    expect(actions.renameRule).not.toHaveBeenCalled();
    expect(actions.saveRuleVersion).toHaveBeenCalledWith("acme", "p-1", {
      effect: "allow",
      text: "new",
    });
  });

  it("stores nothing where the name is refused", async () => {
    actions.renameRule.mockResolvedValue({ ok: false, message: "taken" });
    await expect(edit("New", "new")).rejects.toThrow("taken");
    expect(actions.saveRuleVersion).not.toHaveBeenCalled();
  });
});
