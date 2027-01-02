//! Undoing a rule's write from the access log (ADR-0473 decision 10).

use entity::hold_orgs;

use super::asker_cases::bot_of;
use super::*;

const ADA_WRITES_NO_PERMIT: &str = r#"forbid (
    principal == Iam::User::"grn:acme/iam/user/ada",
    action == Iam::Action::"permit.write",
    resource == Iam::Org::"grn:root/iam/org/acme"
);"#;

const ADA_NEVER_WATCHES: &str = r#"forbid (
    principal == Iam::User::"grn:acme/iam/user/ada",
    action == Iam::Action::"bot.watch",
    resource == Iam::Bot::"grn:acme/iam/bot/bot"
);"#;
const OWEN_BOT: Named = ("Iam::Bot", "grn:acme/iam/bot/owen-bot");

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
    let again = service.undo(ADA, on.id).await.unwrap();
    assert_eq!((again.result, again.changed_by.as_str()), (NEVER, OWEN.1));
    assert!(again.changed_at.is_some());
    let undoing = service.undo(OWEN, off.id).await.unwrap();
    assert_eq!((undoing.result, undoing.changed_by.as_str()), (NEVER, ""));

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

/// Makes `slug` of `body` and switches it on and off again, as the
/// owner, and answers the line of the switching off.
async fn switched_off(service: &mut Platform, slug: &str, body: PolicyBody) -> i64 {
    service.create(Some(OWEN), slug, body).await.unwrap();
    service.activate(Some(OWEN), slug).await.unwrap();
    service.deactivate(Some(OWEN), slug).await.unwrap();
    service.line(OWEN, slug, "deactivated").await.id
}

/// Switching a `permit` back on is granting it again, and a role link is
/// written only by who holds the role: losing either leaves the line.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_permit_and_a_role_link_are_undone_only_by_who_may_grant_them(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    let granted = switched_off(&mut service, "a-permit", permit(LEE_WATCHES_BOT)).await;
    let owner = switched_off(&mut service, "kim-owner", role_link(Role::Owner, KIM)).await;
    service
        .create(Some(OWEN), "bar", guardrail(ADA_WRITES_NO_PERMIT))
        .await
        .unwrap();
    service.activate(Some(OWEN), "bar").await.unwrap();

    for (slug, id) in [("a-permit", granted), ("kim-owner", owner)] {
        assert!(!service.line(ADA, slug, "deactivated").await.undoable);
        refused(service.undo(ADA, id).await, Code::PermissionDenied);
        assert!(!service.stands(slug).await.0);
        assert!(service.line(OWEN, slug, "deactivated").await.undoable);
        assert_eq!(service.undone(OWEN, id).await, UNDONE);
        assert!(service.stands(slug).await.0);
    }
}

/// A bot undoing for a person is asked of the person, the bot and who
/// asked it, and the undoing is recorded as theirs.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn an_undoing_by_a_bot_is_asked_of_each_party_and_recorded_so(pool: PgPool) {
    seed(&pool).await;
    bot_of(&pool, ADA_BOT, Some(ADA), Some(Role::Admin)).await;
    bot_of(&pool, OWEN_BOT, Some(OWEN), None).await;
    let mut service = platform(pool).await;
    let off = switched_off(&mut service, "a-rule", guardrail(NO_ONE_WATCHES_BOT)).await;

    // Kim, who asked ada's bot, holds no right, nor does owen's bot.
    for (writer, bot, asker) in [(ADA, ADA_BOT, KIM), (OWEN, OWEN_BOT, OWEN)] {
        service.behind = Some((bot, vec![asker]));
        refused(service.undo(writer, off).await, Code::PermissionDenied);
        service.behind = None;
        assert!(!service.stands("a-rule").await.0);
    }

    service.behind = Some((ADA_BOT, vec![OWEN]));
    assert_eq!(service.undone(ADA, off).await, UNDONE);
    service.behind = None;
    let on = service.line(OWEN, "a-rule", "activated").await;
    assert_eq!(on.undoes.as_ref().unwrap().id, off);
    assert_eq!(on.actor, ADA_BOT.1);
    assert_eq!(on.askers, [OWEN.1]);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_line_of_another_organization_or_of_no_write_is_not_found(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    let off = switched_off(&mut service, "a-rule", guardrail(NO_ONE_WATCHES_BOT)).await;

    let request = service.request(pb::UndoWriteRequest {
        writer: subject(GIL),
        org: GLOBEX.into(),
        id: off,
        ..Default::default()
    });
    let answer = service.grpc.undo_write(request).await;
    refused(answer, Code::NotFound);
    refused(service.undo(OWEN, off + 1000).await, Code::NotFound);
    assert!(!service.stands("a-rule").await.0);
}

/// Deleting, making again under the same name and renaming are changes:
/// the earlier line stays though the rule may look as it left it.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_rule_made_again_or_renamed_since_is_changed(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    let first = switched_off(&mut service, "a-rule", guardrail(NO_ONE_WATCHES_BOT)).await;
    service.delete(Some(OWEN), "a-rule").await.unwrap();
    assert_eq!(service.undone(OWEN, first).await, CHANGED);
    let second = switched_off(&mut service, "a-rule", guardrail(NO_ONE_WATCHES_BOT)).await;
    assert_eq!(service.undone(OWEN, first).await, CHANGED);

    service.rename(Some(OWEN), "a-rule", "hush").await.unwrap();
    assert_eq!(service.undone(OWEN, second).await, CHANGED);
    assert!(!service.stands("a-rule").await.0);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn two_presses_at_once_undo_once(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    let mut other = platform(pool).await;
    let off = switched_off(&mut service, "a-rule", guardrail(NO_ONE_WATCHES_BOT)).await;

    let (one, two) = tokio::join!(service.undone(OWEN, off), other.undone(OWEN, off));
    let mut answers = [one, two];
    answers.sort_unstable();
    let mut expected = [UNDONE, NEVER];
    expected.sort_unstable();
    assert_eq!(answers, expected);
}

/// What an app's install wrote is the platform's.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_rule_of_an_install_is_not_undone(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    let off = switched_off(&mut service, "install-a", guardrail(NO_ONE_WATCHES_BOT)).await;

    assert!(
        !service
            .line(OWEN, "install-a", "deactivated")
            .await
            .undoable
    );
    assert_eq!(service.undone(OWEN, off).await, NEVER);
    assert!(!service.stands("install-a").await.0);
}

/// Reading the log waits for no write.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn the_log_is_read_while_the_organization_is_being_written(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    switched_off(&mut service, "a-rule", guardrail(NO_ONE_WATCHES_BOT)).await;
    let mut held = pool.begin().await.unwrap();
    hold_orgs(&mut held, [&OrgGrn::new(ACME)]).await.unwrap();
    sqlx::query("SELECT 1 FROM policies WHERE grn = $1 FOR UPDATE")
        .bind(policy_of("a-rule"))
        .execute(&mut *held)
        .await
        .unwrap();

    let read = tokio::time::timeout(
        std::time::Duration::from_secs(3),
        service.line(OWEN, "a-rule", "deactivated"),
    )
    .await
    .expect("the log is read");
    assert!(read.undoable);
}
