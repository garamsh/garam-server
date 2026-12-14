use cedar_policy::{Policy, PolicyId, PolicySet, Schema, Template, ValidationMode, Validator};

use crate::error::Error;

/// Each file holds one policy, and its stem is that policy's id, which
/// is what a decision's reasons name. The ten `operator-` files are the
/// delegable operations, one policy each (ADR-0146).
const POLICIES: [(&str, &str); 18] = [
    (
        "tenant-isolation",
        include_str!("../../../system-policies/tenant-isolation.cedar"),
    ),
    (
        "bot-message-send",
        include_str!("../../../system-policies/bot-message-send.cedar"),
    ),
    (
        "bot-pc-actions",
        include_str!("../../../system-policies/bot-pc-actions.cedar"),
    ),
    (
        "bot-product-work",
        include_str!("../../../system-policies/bot-product-work.cedar"),
    ),
    (
        "bot-cowork-work",
        include_str!("../../../system-policies/bot-cowork-work.cedar"),
    ),
    (
        "installation-message-send",
        include_str!("../../../system-policies/installation-message-send.cedar"),
    ),
    (
        "installation-bot-host",
        include_str!("../../../system-policies/installation-bot-host.cedar"),
    ),
    (
        "operator-bot-create",
        include_str!("../../../system-policies/operator-bot-create.cedar"),
    ),
    (
        "operator-bot-configure",
        include_str!("../../../system-policies/operator-bot-configure.cedar"),
    ),
    (
        "operator-bot-activate",
        include_str!("../../../system-policies/operator-bot-activate.cedar"),
    ),
    (
        "operator-bot-recover",
        include_str!("../../../system-policies/operator-bot-recover.cedar"),
    ),
    (
        "operator-bot-template-read",
        include_str!("../../../system-policies/operator-bot-template-read.cedar"),
    ),
    (
        "operator-bot-template-publish",
        include_str!("../../../system-policies/operator-bot-template-publish.cedar"),
    ),
    (
        "operator-execution-profile-read",
        include_str!("../../../system-policies/operator-execution-profile-read.cedar"),
    ),
    (
        "operator-bot-execution-read",
        include_str!("../../../system-policies/operator-bot-execution-read.cedar"),
    ),
    (
        "operator-operator-read",
        include_str!("../../../system-policies/operator-operator-read.cedar"),
    ),
    (
        "operator-bot-replace",
        include_str!("../../../system-policies/operator-bot-replace.cedar"),
    ),
    (
        "supervisor-bot-activate",
        include_str!("../../../system-policies/supervisor-bot-activate.cedar"),
    ),
];

const TEMPLATES: [(&str, &str); 6] = [
    (
        "role-org-owner",
        include_str!("../../../system-policies/role-org-owner.cedar"),
    ),
    (
        "role-org-admin",
        include_str!("../../../system-policies/role-org-admin.cedar"),
    ),
    (
        "role-org-member",
        include_str!("../../../system-policies/role-org-member.cedar"),
    ),
    (
        "role-scoped-owner",
        include_str!("../../../system-policies/role-scoped-owner.cedar"),
    ),
    (
        "role-scoped-admin",
        include_str!("../../../system-policies/role-scoped-admin.cedar"),
    ),
    (
        "role-scoped-member",
        include_str!("../../../system-policies/role-scoped-member.cedar"),
    ),
];

/// Parses the system tier and validates it strictly against the schema.
pub(crate) fn load(schema: &Schema) -> Result<PolicySet, Error> {
    let mut tier = PolicySet::new();
    for (id, source) in POLICIES {
        let policy =
            Policy::parse(Some(PolicyId::new(id)), source).map_err(|error| refused(id, &error))?;
        tier.add(policy).map_err(|error| refused(id, &error))?;
    }
    for (id, source) in TEMPLATES {
        let template = Template::parse(Some(PolicyId::new(id)), source)
            .map_err(|error| refused(id, &error))?;
        tier.add_template(template)
            .map_err(|error| refused(id, &error))?;
    }
    let validation = Validator::new(schema.clone()).validate(&tier, ValidationMode::Strict);
    if validation.validation_passed() {
        return Ok(tier);
    }
    let errors: Vec<String> = validation
        .validation_errors()
        .map(ToString::to_string)
        .collect();
    Err(Error::SystemTier(errors.join("; ")))
}

fn refused(id: &str, error: &dyn std::error::Error) -> Error {
    Error::SystemTier(format!("{id}: {error}"))
}

#[cfg(test)]
mod tests {
    use std::collections::BTreeSet;
    use std::fs;

    use super::{POLICIES, TEMPLATES};

    #[test]
    fn every_file_in_system_policies_is_loaded() {
        let folder = concat!(env!("CARGO_MANIFEST_DIR"), "/../../system-policies");
        let on_disk: BTreeSet<String> = fs::read_dir(folder)
            .unwrap()
            .map(|entry| entry.unwrap().path())
            .filter(|path| path.extension().is_some_and(|ext| ext == "cedar"))
            .map(|path| path.file_stem().unwrap().to_string_lossy().into_owned())
            .collect();
        let loaded: BTreeSet<String> = POLICIES
            .iter()
            .chain(TEMPLATES.iter())
            .map(|(id, _)| (*id).to_string())
            .collect();

        assert!(!on_disk.is_empty());
        assert_eq!(on_disk, loaded);
    }
}
