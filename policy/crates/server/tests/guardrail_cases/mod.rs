//! Loosening a guardrail whoever loosens it may be under (ADR-0473
//! decision 5).

use sqlx::PgPool;
use tonic::Code;

use super::*;

const FORBIDS_ADA: &str = r#"forbid (
    principal == Iam::User::"grn:acme/iam/user/ada",
    action == Iam::Action::"org.read",
    resource
);"#;
const FORBIDS_KIM: &str = r#"forbid (
    principal == Iam::User::"grn:acme/iam/user/kim",
    action == Iam::Action::"org.read",
    resource
);"#;
const FORBIDS_PEOPLE: &str = r#"forbid (
    principal is Iam::User,
    action == Iam::Action::"org.read",
    resource
);"#;

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_guardrail_on_the_writer_is_loosened_by_an_owner_alone(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    for (slug, source) in [
        ("on-ada", FORBIDS_ADA),
        ("on-kim", FORBIDS_KIM),
        ("on-people", FORBIDS_PEOPLE),
    ] {
        service
            .create(Some(OWEN), slug, guardrail(source))
            .await
            .unwrap();
        service.activate(Some(OWEN), slug).await.unwrap();
    }

    // Ada is under it: no step that loosens it is ada's.
    refused(
        service.deactivate(Some(ADA), "on-ada").await,
        Code::PermissionDenied,
    );
    refused(
        service.delete(Some(ADA), "on-ada").await,
        Code::PermissionDenied,
    );
    refused(
        service
            .append(Some(ADA), "on-ada", guardrail(FORBIDS_KIM))
            .await,
        Code::PermissionDenied,
    );
    refused(
        service.roll_back(Some(ADA), "on-ada", 1).await,
        Code::PermissionDenied,
    );
    // One on somebody else, and one on everybody, ask nothing more.
    service.deactivate(Some(ADA), "on-kim").await.unwrap();
    service.deactivate(Some(ADA), "on-people").await.unwrap();
    // The owner loosens one that names ada.
    service.deactivate(Some(OWEN), "on-ada").await.unwrap();
}
