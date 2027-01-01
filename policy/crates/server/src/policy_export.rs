//! What an organization holds here, for the file of the company's data
//! (ADR-0479 decision 4): every version of its policies and every record
//! of a write or a denial. The platform asks for itself, so nothing is
//! evaluated, and no rule of the organization leaves a row out.

use crate::caller::Principal;
use crate::policy_service::Service;
use crate::policy_write::{at, audit_record_of, body_to_proto, org_of, platform_only, summary_of};
use crate::proto;
use crate::status::ServiceError;

/// The most rows one page holds.
const MAX_PAGE: i32 = 100;

impl<P, E> Service<P, E> {
    /// A page of the versions of the organization's policies.
    pub(crate) async fn export_policies(
        &self,
        principal: &Principal,
        request: &proto::ExportPoliciesRequest,
    ) -> Result<proto::ExportPoliciesResponse, ServiceError> {
        platform_only(principal, "a company's policies")?;
        let org = org_of(&request.org)?;
        let limit = limit_of(request.limit)?;
        let after = (request.after_policy.as_str(), request.after_version);
        let kept = self.store()?.kept(&org, after, limit).await?;
        Ok(proto::ExportPoliciesResponse {
            versions: kept
                .iter()
                .map(|kept| proto::ExportedVersion {
                    policy: Some(proto::PolicySummary {
                        updated_at: Some(at(kept.updated_at)),
                        ..summary_of(&kept.summary)
                    }),
                    policy_created_at: Some(at(kept.created_at)),
                    divided_actions: kept.divided,
                    version: Some(proto::PolicyVersion {
                        version: kept.version.version,
                        body: Some(body_to_proto(&kept.version.body.content())),
                        created_by: kept.version.created_by.clone(),
                        created_at: Some(at(kept.version.created_at)),
                    }),
                })
                .collect(),
        })
    }

    /// A page of the organization's records of writes and denials.
    pub(crate) async fn export_audit_records(
        &self,
        principal: &Principal,
        request: &proto::ExportAuditRecordsRequest,
    ) -> Result<proto::ExportAuditRecordsResponse, ServiceError> {
        platform_only(principal, "a company's records")?;
        let org = org_of(&request.org)?;
        let limit = limit_of(request.limit)?;
        let recorder = self
            .recorder
            .as_ref()
            .ok_or(ServiceError::AuditUnavailable)?;
        let kept = recorder.kept(org.as_str(), request.after, limit).await?;
        Ok(proto::ExportAuditRecordsResponse {
            records: kept.iter().map(audit_record_of).collect(),
        })
    }
}

/// The page asked for. A limit past the most is refused, as a shorter
/// page than the one asked for says that it is the last.
fn limit_of(asked: i32) -> Result<i64, ServiceError> {
    if !(1..=MAX_PAGE).contains(&asked) {
        return Err(ServiceError::Malformed(format!(
            "limit is not from 1 to {MAX_PAGE}"
        )));
    }
    Ok(i64::from(asked))
}
