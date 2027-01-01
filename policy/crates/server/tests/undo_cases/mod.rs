//! Undoing a rule's write from the access log (ADR-0473 decision 10).

use super::*;

const ADA_NEVER_WATCHES: &str = r#"forbid (
    principal == Iam::User::"grn:acme/iam/user/ada",
    action == Iam::Action::"bot.watch",
    resource == Iam::Bot::"grn:acme/iam/bot/bot"
);"#;

impl Platform {
    async fn undo(
        &mut self,
        writer: Named,
        id: i64,
    ) -> Result<pb::UndoWriteResponse, tonic::Status> {
        let request = self.request(pb::UndoWriteRequest {
            actor: self.bot(),
            askers: self.askers(),
            writer: subject(writer),
            org: ACME.into(),
            id,
            needs_carried: self.needs,
        });
        Ok(self.grpc.undo_write(request).await?.into_inner())
    }

    async fn undone(&mut self, writer: Named, id: i64) -> i32 {
        self.undo(writer, id).await.unwrap().result
    }

    /// The newest write of `slug` that did `outcome`, as `reader` is
    /// answered it.
    async fn line(&mut self, reader: Named, slug: &str, outcome: &str) -> pb::AuditRecord {
        self.access(reader, None, 101)
            .await
            .unwrap()
            .into_iter()
            .find(|record| record.resource == policy_of(slug) && record.outcome == outcome)
            .unwrap_or_else(|| panic!("no {outcome} line of {slug}"))
    }

    async fn stands(&mut self, slug: &str) -> (bool, i32) {
        let read = self.get(Some(OWEN), ACME, &policy_of(slug)).await.unwrap();
        let summary = read.policy.unwrap();
        (
            summary.status == pb::PolicyStatus::Active as i32,
            summary.default_version,
        )
    }
}

const UNDONE: i32 = pb::UndoResult::Undone as i32;
const NEVER: i32 = pb::UndoResult::Never as i32;
const CHANGED: i32 = pb::UndoResult::Changed as i32;

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_switch_and_a_version_are_undone_once_and_the_two_lines_name_each_other(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    service
        .create(Some(OWEN), "a-rule", guardrail(NO_ONE_WATCHES_BOT))
        .await
        .unwrap();
    service
        .append(Some(OWEN), "a-rule", guardrail(NO_ONE_READS_BOT))
        .await
        .unwrap();

    service.activate(Some(OWEN), "a-rule").await.unwrap();
    let on = service.line(OWEN, "a-rule", "activated").await;
    assert!(on.undoable);
    assert_eq!(service.undone(OWEN, on.id).await, UNDONE);
    assert_eq!(service.stands("a-rule").await, (false, 1));
    let on = service.line(OWEN, "a-rule", "activated").await;
    let off = service.line(OWEN, "a-rule", "deactivated").await;
    assert_eq!(on.undone_by.as_ref().unwrap().id, off.id);
    assert_eq!(on.undone_by.as_ref().unwrap().subject, OWEN.1);
    assert_eq!(off.undoes.as_ref().unwrap().id, on.id);
    assert!(!on.undoable && !off.undoable);
    assert_eq!(service.undone(OWEN, on.id).await, NEVER);
    assert_eq!(service.undone(OWEN, off.id).await, NEVER);

    service.roll_back(Some(OWEN), "a-rule", 2).await.unwrap();
    let moved = service.line(OWEN, "a-rule", "rolled-back").await;
    assert_eq!(service.undone(OWEN, moved.id).await, UNDONE);
    assert_eq!(service.stands("a-rule").await, (false, 1));

    service.activate(Some(OWEN), "a-rule").await.unwrap();
    let request = service.request(pb::DeactivatePolicyRequest {
        writer: subject(OWEN),
        org: ACME.into(),
        policy: policy_of("a-rule"),
        ..Default::default()
    });
    service.grpc.deactivate_policy(request).await.unwrap();
    let off = service.line(OWEN, "a-rule", "deactivated").await;
    assert!(off.undoable);
    assert_eq!(service.undone(OWEN, off.id).await, UNDONE);
    assert_eq!(service.stands("a-rule").await, (true, 1));
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_rule_changed_since_says_who_changed_it_and_stays(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    service
        .create(Some(OWEN), "a-rule", guardrail(NO_ONE_WATCHES_BOT))
        .await
        .unwrap();
    service.activate(Some(OWEN), "a-rule").await.unwrap();
    let on = service.line(OWEN, "a-rule", "activated").await;
    service
        .append(Some(ADA), "a-rule", guardrail(NO_ONE_READS_BOT))
        .await
        .unwrap();

    assert!(!service.line(OWEN, "a-rule", "activated").await.undoable);
    let refused = service.undo(OWEN, on.id).await.unwrap();
    assert_eq!(refused.result, CHANGED);
    assert_eq!(refused.changed_by, ADA.1);
    assert!(refused.changed_at.is_some());
    assert_eq!(service.stands("a-rule").await, (true, 1));
}

/// Switching on what is on changes nothing, so there is nothing to
/// undo.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_write_that_switched_nothing_is_not_undone(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    service
        .create(Some(OWEN), "a-rule", guardrail(NO_ONE_WATCHES_BOT))
        .await
        .unwrap();
    service.activate(Some(OWEN), "a-rule").await.unwrap();
    service.activate(Some(OWEN), "a-rule").await.unwrap();

    let again = service.line(OWEN, "a-rule", "activated").await;
    assert!(!again.undoable);
    assert_eq!(service.undone(OWEN, again.id).await, NEVER);
    assert_eq!(service.stands("a-rule").await, (true, 1));
}

/// Undoing asks what the reverse asks: switching a guardrail on a
/// person off takes an owner, and reading that is no denial.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn an_undoing_is_asked_as_its_reverse_and_listing_records_no_denial(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    service
        .create(Some(OWEN), "on-ada", guardrail(ADA_NEVER_WATCHES))
        .await
        .unwrap();
    service.activate(Some(OWEN), "on-ada").await.unwrap();

    let to_ada = service.line(ADA, "on-ada", "activated").await;
    assert!(!to_ada.undoable);
    assert!(service.line(OWEN, "on-ada", "activated").await.undoable);
    let read = service.access(ADA, None, 101).await.unwrap();
    assert!(
        read.iter()
            .all(|record| record.kind != pb::AuditRecordKind::Denial as i32),
        "{read:?}"
    );

    refused(service.undo(ADA, to_ada.id).await, Code::PermissionDenied);
    assert_eq!(service.stands("on-ada").await, (true, 1));
    assert_eq!(service.undone(OWEN, to_ada.id).await, UNDONE);
    assert_eq!(service.stands("on-ada").await, (false, 1));
}
