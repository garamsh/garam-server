//! The write of an organization's policies over gRPC (ADR-0146 item 3).
//! The platform alone calls it, and every call names the writer whose
//! action the service evaluates on the organization, in the
//! transaction that stores (ADR-0473 decision 6).

use std::str::FromStr;

use audit::{Reverse, Undoable};
use cedar_policy::{EntityId, EntityTypeName, EntityUid, Policy};
use decision::{
    BatchSource, Cause, Engine, EntityRef, EntitySource, Error, Hold, OnePass, OrgGrn, OrgPolicies,
    PolicySource, Role, RoleScope, entity_uid, hold, names_principal, on_everybody,
};
use entity::{EntityStore, Held, carried_on};
use grant::{
    Body, BodyKind, Content, Listed, NewPolicy, OrgWrite, PermitRight, PolicyStore, Readings,
    Status, Step, Summary, Version, action_for, names_document_policy,
};
use manifest::is_slug;
use prost::Message;
use tokio::sync::SemaphorePermit;

use crate::caller::{Caller, Principal};
use crate::entity_changes;
use crate::parties::Parties;
use crate::policy_check::choices_to;
use crate::policy_service::{Acting, MAX_CHANGES, Service};
use crate::proto;
use crate::status::ServiceError;

/// The most organizations one `RecordCarried` names.
const MAX_ORGS: usize = 1000;

/// How `guardrail` may be on `party` asking something of `org`, by what
/// `entities` says of the party.
async fn held_on(
    guardrail: &Policy,
    party: &EntityUid,
    org: &OrgGrn,
    entities: &impl EntitySource,
) -> Result<Option<Hold>, ServiceError> {
    let on = entity_uid(EntityRef {
        entity_type: "Iam::Org",
        id: org.as_str(),
    })
    .map_err(Error::Evaluation)?;
    let slice = entities
        .slice(party, &on)
        .await
        .map_err(Error::EntityRead)?;
    Ok(hold(guardrail, party, &slice.entities)?)
}

/// Whether a write with no writer is one a membership makes. A role
/// link is written or removed from a membership with no writer: its
/// creation, its activation and its removal. Appending a version and
/// rolling back are an administrator's choices.
const fn unwritten(step: Step) -> bool {
    matches!(step, Step::Create | Step::Activate | Step::Remove)
}

/// Whether the step on this kind is a `permit`'s write, which asks
/// `iam:permit.write` as a right. A `permit`'s removal only narrows.
const fn needs_right(kind: BodyKind, step: Step) -> bool {
    matches!(kind, BodyKind::Permit) && !matches!(step, Step::Remove)
}

/// The caller and the parties a write is recorded as made by.
fn origin_of(
    principal: &Principal,
    parties: Option<&Parties<'_>>,
    part_of_change: Option<i64>,
) -> audit::Origin {
    let Acting { bot, askers } = parties.map(Parties::acting).unwrap_or_default();
    audit::Origin {
        service: principal.sub(),
        subject: parties.map(|parties| parties.writer.id.clone()),
        actor: bot,
        askers,
        part_of_change,
        undoes: None,
    }
}

/// The number of the platform's change a write states it is part of:
/// empty for none, and otherwise a positive integer written in decimal
/// with no sign and no leading zero.
fn change_of(stated: &str) -> Result<Option<i64>, ServiceError> {
    if stated.is_empty() {
        return Ok(None);
    }
    stated
        .parse::<i64>()
        .ok()
        .filter(|number| *number > 0 && number.to_string() == stated)
        .map(Some)
        .ok_or_else(|| {
            ServiceError::Malformed("part_of_change is not a change's number".to_owned())
        })
}

/// An action only the role holds, the evidence a writer holds it: the
/// owner alone may delete the organization, an administrator may update
/// it, and every member reads it. The worker role is a bot's, which no
/// writer holds, so a writer who links it holds the administrator's
/// evidence (ADR-0351).
const fn evidence_of(role: Role) -> &'static str {
    match role {
        Role::Owner => "iam:org.delete",
        Role::Admin | Role::Worker => "iam:org.update",
        Role::Member => "iam:org.read",
    }
}

/// An organization's policies as a role is asked of: its role links
/// alone, so neither a guardrail nor a `permit` decides who holds one.
pub(crate) struct RolesOnly<'a, P>(pub(crate) &'a P);

impl<P: PolicySource + Sync> PolicySource for RolesOnly<'_, P> {
    async fn active(&self, org: &OrgGrn) -> Result<OrgPolicies, Cause> {
        let policies = self.0.active(org).await?;
        Ok(OrgPolicies {
            guardrails: Vec::new(),
            earlier: Default::default(),
            both: Default::default(),
            permits: Vec::new(),
            ..policies
        })
    }
}

/// The active policies of one organization, read once.
struct ActiveOf {
    org: OrgGrn,
    policies: OrgPolicies,
}

impl PolicySource for ActiveOf {
    async fn active(&self, org: &OrgGrn) -> Result<OrgPolicies, Cause> {
        if *org == self.org {
            return Ok(self.policies.clone());
        }
        Err(format!("the policies of {org} were not read").into())
    }
}

/// Who the writer of a call is, the bot that acts for them and who the
/// bot was asked by, as a request states them.
type Stated<'a> = (
    Option<&'a proto::Subject>,
    Option<&'a proto::Actor>,
    &'a [proto::Subject],
);

/// What a write's parties are asked by, read under the organization's
/// lock. The parties are many, and the policies are joined for them once.
struct Grounds {
    policies: OnePass<ActiveOf>,
    entities: Held,
}

/// Where a decision reads the rule it is about.
trait Rules: Send + Sync {
    fn get(&mut self, grn: &str) -> impl Future<Output = Result<Summary, grant::Error>> + Send;
    fn versions(
        &mut self,
        grn: &str,
    ) -> impl Future<Output = Result<Vec<Version>, grant::Error>> + Send;
}

impl Rules for OrgWrite {
    async fn get(&mut self, grn: &str) -> Result<Summary, grant::Error> {
        OrgWrite::get(self, grn).await
    }

    async fn versions(&mut self, grn: &str) -> Result<Vec<Version>, grant::Error> {
        OrgWrite::versions(self, grn).await
    }
}

/// The rules as they stand, read with no lock, to say what could be
/// asked. The press asks again under the lock.
struct AsTheyStand {
    policies: PolicyStore,
    org: OrgGrn,
}

impl Rules for AsTheyStand {
    async fn get(&mut self, grn: &str) -> Result<Summary, grant::Error> {
        self.policies.get(&self.org, grn).await
    }

    async fn versions(&mut self, grn: &str) -> Result<Vec<Version>, grant::Error> {
        self.policies.versions(&self.org, grn).await
    }
}

/// One write as it is decided. What it is decided from and what it
/// stores are of one transaction, under the organization's lock. A list
/// asking what could be done decides [`AsTheyStand`] instead.
struct Deciding<'a, R = OrgWrite> {
    principal: &'a Principal,
    org: OrgGrn,
    parties: Option<Parties<'a>>,
    /// Read where there is a writer to ask.
    grounds: Option<Grounds>,
    write: R,
    _turn: Option<SemaphorePermit<'a>>,
    /// Whether nothing is asked to be done, only whether it could be, so
    /// that a refusal is no denial.
    quiet: bool,
}

/// The stores a write reads and changes in one transaction.
#[derive(Debug, Clone)]
pub(crate) struct Stores {
    policies: PolicyStore,
    entities: EntityStore,
}

impl<P, E> Service<P, E> {
    /// Gives the service the stores its write RPCs write to and read
    /// from, which are one database. Without them they answer
    /// `UNAVAILABLE`.
    #[must_use]
    pub fn writing_to(mut self, policies: PolicyStore, entities: EntityStore) -> Self {
        self.stores = Some(Stores { policies, entities });
        self
    }

    fn stores(&self) -> Result<&Stores, ServiceError> {
        self.stores.as_ref().ok_or(ServiceError::WritesUnavailable)
    }

    pub(crate) fn store(&self) -> Result<&PolicyStore, ServiceError> {
        Ok(&self.stores()?.policies)
    }

    /// Waits for one of the turns the writes share.
    async fn write_turn(&self) -> Result<SemaphorePermit<'_>, ServiceError> {
        self.writes
            .acquire()
            .await
            .map_err(|_| ServiceError::WritesUnavailable)
    }
}

impl<P: PolicySource + Sync, E: EntitySource + Sync> Service<P, E> {
    /// Keeps up to which number the service was told of each
    /// organization.
    pub(crate) async fn record_carried(
        &self,
        principal: &Principal,
        request: &proto::RecordCarriedRequest,
    ) -> Result<proto::RecordCarriedResponse, ServiceError> {
        platform_only(principal, "what was carried")?;
        if request.orgs.len() > MAX_ORGS {
            return Err(ServiceError::TooManyOrgs { max: MAX_ORGS });
        }
        let orgs = request
            .orgs
            .iter()
            .map(|told| {
                if told.number <= 0 {
                    return Err(ServiceError::Malformed(
                        "a number is not above zero".to_owned(),
                    ));
                }
                Ok((org_of(&told.org)?, told.number))
            })
            .collect::<Result<Vec<_>, _>>()?;
        let ahead = self
            .stores()?
            .entities
            .record_carried(&orgs)
            .await
            .map_err(ServiceError::EntityWrite)?
            .into_iter()
            .map(|(org, number)| proto::OrgCarried { org, number })
            .collect();
        Ok(proto::RecordCarriedResponse { ahead })
    }

    /// Takes the organization's lock for a write, and reads what its
    /// parties are asked by. `part_of_change` is the number of the
    /// platform's change the write is part of, and `needs_carried` that
    /// of the last change of who is in what it rests on. Where the
    /// service was not told so far, nothing is decided: it answers at
    /// once, and waits for nothing (ADR-0473 decision 7).
    async fn deciding<'a>(
        &'a self,
        principal: &'a Principal,
        org: &str,
        (writer, actor, askers): Stated<'a>,
        (part_of_change, needs_carried): (Option<i64>, i64),
    ) -> Result<Deciding<'a>, ServiceError> {
        platform_only(principal, "a policy write")?;
        let stores = self.stores()?;
        let org = org_of(org)?;
        let parties = self.parties(&org, writer, actor, askers)?;
        if needs_carried < 0 {
            return Err(ServiceError::Malformed(
                "needs_carried is not a number of changes".to_owned(),
            ));
        }
        let origin = origin_of(principal, parties.as_ref(), part_of_change);
        let turn = self.write_turn().await?;
        let mut write = stores.policies.acting(origin).begin(&org).await?;
        if needs_carried > 0
            && carried_on(write.connection(), &org)
                .await
                .map_err(|error| Error::EntityRead(error.into()))?
                < needs_carried
        {
            return Err(ServiceError::Behind);
        }
        let grounds = match &parties {
            None => None,
            Some(parties) => {
                let policies = write.active_policies().await?;
                let mut named = parties.entities()?;
                named.push(
                    entity_uid(EntityRef {
                        entity_type: "Iam::Org",
                        id: org.as_str(),
                    })
                    .map_err(Error::Evaluation)?,
                );
                let entities = stores
                    .entities
                    .hold_on(write.connection(), &named)
                    .await
                    .map_err(|error| Error::EntityRead(error.into()))?;
                Self::whose_bots(parties, &entities).await?;
                Some(Grounds {
                    policies: OnePass::new(ActiveOf {
                        org: org.clone(),
                        policies,
                    }),
                    entities,
                })
            }
        };
        Ok(Deciding {
            principal,
            org,
            parties,
            grounds,
            write,
            _turn: Some(turn),
            quiet: false,
        })
    }

    /// Settles whether the write may go on, and gives the right to
    /// write a `permit` where the step needs one. Each of the parties
    /// holds each role a link names, and the action its step takes, and
    /// none writes under an identifier reserved to the platform (ADR-0161,
    /// ADR-0163): that refusal is a denial of the step's action,
    /// recorded as a missing role is.
    async fn authorize<R: Rules>(
        &self,
        deciding: &Deciding<'_, R>,
        (kind, step): (BodyKind, Step),
        (policy, roles): (&str, &[Role]),
    ) -> Result<Option<PermitRight>, ServiceError> {
        let Deciding { principal, org, .. } = deciding;
        let (Some(parties), Some(grounds)) = (&deciding.parties, &deciding.grounds) else {
            if unwritten(step)
                && (kind == BodyKind::RoleLink || grant::is_document_policy(org, policy))
            {
                return Ok(None);
            }
            return Err(ServiceError::NoWriter);
        };
        let action = action_for(kind, step);
        let asked_by = (!deciding.quiet).then_some(*principal);
        let refuse = || {
            let Some(principal) = asked_by else {
                return;
            };
            self.record_denial(
                principal,
                (&parties.writer.id, action, org.as_str()),
                &parties.acting(),
                &[],
            );
        };
        if grant::reserved(org, policy) {
            refuse();
            return Err(ServiceError::Reserved(policy.to_owned()));
        }
        let roles_only = OnePass::new(RolesOnly(&grounds.policies));
        for role in roles {
            let without = self
                .denied(
                    None,
                    org,
                    parties,
                    evidence_of(*role),
                    (&roles_only, &grounds.entities),
                )
                .await?;
            if let Some(writer) = without {
                refuse();
                return Err(ServiceError::RoleNotHeld {
                    writer,
                    role: *role,
                });
            }
        }
        let sources = (&grounds.policies, &grounds.entities);
        if needs_right(kind, step) {
            return self
                .permit_right(asked_by, org, parties, action, sources)
                .await
                .map(Some);
        }
        if let Some(writer) = self.denied(asked_by, org, parties, action, sources).await? {
            return Err(ServiceError::WriterDenied { writer, action });
        }
        Ok(None)
    }

    pub(crate) async fn create_policy(
        &self,
        principal: &Principal,
        request: &proto::CreatePolicyRequest,
    ) -> Result<proto::CreatePolicyResponse, ServiceError> {
        let writer = request.writer.as_ref();
        let deciding = self
            .deciding(
                principal,
                &request.org,
                (
                    request.writer.as_ref(),
                    request.actor.as_ref(),
                    &request.askers,
                ),
                (change_of(&request.part_of_change)?, request.needs_carried),
            )
            .await?;
        let org = &deciding.org;
        let wanted = request.body.as_ref().ok_or(ServiceError::Missing("body"))?;
        let roles = roles_of(wanted)?;
        let right = self
            .authorize(
                &deciding,
                (kind_of(wanted)?, Step::Create),
                (&request.policy, &roles),
            )
            .await?;
        let body = self.body_of(org, wanted, right.as_ref(), (writer, &request.policy))?;
        if grant::reserved(org, &request.policy)
            && !grant::names_link(org, &request.policy, &body.content())
            && !grant::names_document_policy(org, &request.policy, &body.content())
        {
            return Err(ServiceError::Reserved(request.policy.clone()));
        }
        let created_by = deciding.author();
        deciding
            .write
            .create(NewPolicy {
                grn: &request.policy,
                name: &request.name,
                body,
                created_by: &created_by,
            })
            .await?;
        Ok(proto::CreatePolicyResponse {})
    }

    pub(crate) async fn append_policy_version(
        &self,
        principal: &Principal,
        request: &proto::AppendPolicyVersionRequest,
    ) -> Result<proto::AppendPolicyVersionResponse, ServiceError> {
        let writer = request.writer.as_ref();
        let mut deciding = self
            .deciding(
                principal,
                &request.org,
                (
                    request.writer.as_ref(),
                    request.actor.as_ref(),
                    &request.askers,
                ),
                (None, request.needs_carried),
            )
            .await?;
        let wanted = request.body.as_ref().ok_or(ServiceError::Missing("body"))?;
        let existing = self.lookup(&mut deciding, &request.policy).await?;
        if kind_of(wanted)? != existing.kind {
            return Err(grant::Error::KindChange(request.policy.clone()).into());
        }
        // Every role the policy has ever linked, and the one it would.
        let mut roles = deciding.roles_in(&existing).await?;
        for role in roles_of(wanted)? {
            if !roles.contains(&role) {
                roles.push(role);
            }
        }
        let right = self
            .authorize(
                &deciding,
                (existing.kind, Step::Append),
                (&request.policy, &roles),
            )
            .await?;
        self.loosening(&deciding, &existing).await?;
        let body = self.body_of(
            &deciding.org,
            wanted,
            right.as_ref(),
            (writer, &request.policy),
        )?;
        let created_by = deciding.author();
        let version = deciding
            .write
            .append_version(&request.policy, &body, &created_by)
            .await?;
        Ok(proto::AppendPolicyVersionResponse { version })
    }

    pub(crate) async fn activate_policy(
        &self,
        principal: &Principal,
        request: &proto::ActivatePolicyRequest,
    ) -> Result<proto::ActivatePolicyResponse, ServiceError> {
        let writer = request.writer.as_ref();
        let mut deciding = self
            .deciding(
                principal,
                &request.org,
                (
                    request.writer.as_ref(),
                    request.actor.as_ref(),
                    &request.askers,
                ),
                (change_of(&request.part_of_change)?, request.needs_carried),
            )
            .await?;
        let existing = self.lookup(&mut deciding, &request.policy).await?;
        deciding.is_its_link(&existing).await?;
        let right = self
            .changing(&mut deciding, &existing, Step::Activate)
            .await?;
        let documents =
            writer.is_none() && grant::is_document_policy(&deciding.org, &request.policy);
        let write = deciding.write;
        match right {
            Some(right) => write.activate_permit(&request.policy, &right).await?,
            None if documents => write.activate_document(&request.policy).await?,
            None => write.activate(&request.policy).await?,
        }
        Ok(proto::ActivatePolicyResponse {})
    }

    pub(crate) async fn roll_back_policy(
        &self,
        principal: &Principal,
        request: &proto::RollBackPolicyRequest,
    ) -> Result<proto::RollBackPolicyResponse, ServiceError> {
        let mut deciding = self
            .deciding(
                principal,
                &request.org,
                (
                    request.writer.as_ref(),
                    request.actor.as_ref(),
                    &request.askers,
                ),
                (None, request.needs_carried),
            )
            .await?;
        let existing = self.lookup(&mut deciding, &request.policy).await?;
        let right = self
            .changing(&mut deciding, &existing, Step::RollBack)
            .await?;
        self.loosening(&deciding, &existing).await?;
        let write = deciding.write;
        match right {
            Some(right) => {
                write
                    .roll_back_permit(&request.policy, request.version, &right)
                    .await?;
            }
            None => write.roll_back(&request.policy, request.version).await?,
        }
        Ok(proto::RollBackPolicyResponse {})
    }

    pub(crate) async fn rename_policy(
        &self,
        principal: &Principal,
        request: &proto::RenamePolicyRequest,
    ) -> Result<proto::RenamePolicyResponse, ServiceError> {
        if request.name.is_empty() {
            return Err(ServiceError::Missing("name"));
        }
        if request.name.chars().count() > audit::NAME_MAX {
            return Err(ServiceError::NameTooLong);
        }
        let mut deciding = self
            .deciding(
                principal,
                &request.org,
                (
                    request.writer.as_ref(),
                    request.actor.as_ref(),
                    &request.askers,
                ),
                (None, request.needs_carried),
            )
            .await?;
        let existing = self.lookup(&mut deciding, &request.policy).await?;
        self.changing(&mut deciding, &existing, Step::Rename)
            .await?;
        deciding
            .write
            .rename(&request.policy, &request.name)
            .await?;
        Ok(proto::RenamePolicyResponse {})
    }

    pub(crate) async fn deactivate_policy(
        &self,
        principal: &Principal,
        request: &proto::DeactivatePolicyRequest,
    ) -> Result<proto::DeactivatePolicyResponse, ServiceError> {
        let mut deciding = self
            .deciding(
                principal,
                &request.org,
                (
                    request.writer.as_ref(),
                    request.actor.as_ref(),
                    &request.askers,
                ),
                (None, request.needs_carried),
            )
            .await?;
        let existing = self.lookup(&mut deciding, &request.policy).await?;
        self.changing(&mut deciding, &existing, Step::Deactivate)
            .await?;
        self.loosening(&deciding, &existing).await?;
        deciding.write.deactivate(&request.policy).await?;
        Ok(proto::DeactivatePolicyResponse {})
    }

    pub(crate) async fn delete_policy(
        &self,
        principal: &Principal,
        request: &proto::DeletePolicyRequest,
    ) -> Result<proto::DeletePolicyResponse, ServiceError> {
        let mut deciding = self
            .deciding(
                principal,
                &request.org,
                (
                    request.writer.as_ref(),
                    request.actor.as_ref(),
                    &request.askers,
                ),
                (change_of(&request.part_of_change)?, request.needs_carried),
            )
            .await?;
        let existing = self.lookup(&mut deciding, &request.policy).await?;
        deciding.is_its_link(&existing).await?;
        self.deleting(&mut deciding, &existing).await?;
        deciding.write.delete(&request.policy).await?;
        Ok(proto::DeletePolicyResponse {})
    }

    /// Refuses unless the parties may delete the stored policy.
    async fn deleting(
        &self,
        deciding: &mut Deciding<'_>,
        existing: &Summary,
    ) -> Result<(), ServiceError> {
        self.changing(deciding, existing, Step::Remove).await?;
        self.loosening(deciding, existing).await
    }

    /// A change of who is in what takes nobody out from under a
    /// guardrail, in whole or in part, but by the Owner's evidence:
    /// where one may be on one of the parties now and would not be on it
    /// just so once the change is made, each of them holds it (ADR-0473
    /// decision 5, ADR-0497).
    pub(crate) async fn check_membership_change(
        &self,
        principal: &Principal,
        request: &proto::CheckMembershipChangeRequest,
    ) -> Result<proto::CheckMembershipChangeResponse, ServiceError> {
        let changes = self.proposed(&request.changes)?;
        let mut deciding = self
            .deciding(
                principal,
                &request.org,
                (
                    request.writer.as_ref(),
                    request.actor.as_ref(),
                    &request.askers,
                ),
                (None, request.needs_carried),
            )
            .await?;
        let Deciding {
            principal,
            org,
            parties,
            grounds,
            write,
            ..
        } = &mut deciding;
        let (Some(parties), Some(grounds)) = (parties, grounds) else {
            return Err(ServiceError::Malformed("writer is missing".to_owned()));
        };
        let org_entity = entity_uid(EntityRef {
            entity_type: "Iam::Org",
            id: org.as_str(),
        })
        .map_err(Error::Evaluation)?;
        let mut named = parties.entities()?;
        named.push(org_entity);
        let after = self
            .stores()?
            .entities
            .hold_proposed(write.connection(), &changes, &named)
            .await
            .map_err(|error| Error::EntityRead(error.into()))?;
        let active = grounds
            .policies
            .active(org)
            .await
            .map_err(Error::PolicyRead)?;
        for guardrail in &active.guardrails {
            if on_everybody(guardrail, org)? {
                continue;
            }
            for (_, party) in parties.asked() {
                let party = entity_uid(party).map_err(Error::Evaluation)?;
                let Some(now) = held_on(guardrail, &party, org, &grounds.entities).await? else {
                    continue;
                };
                if held_on(guardrail, &party, org, &after).await?.as_ref() != Some(&now) {
                    self.held_by_owners(Some(principal), org, parties, grounds)
                        .await?;
                    return Ok(proto::CheckMembershipChangeResponse {});
                }
            }
        }
        Ok(proto::CheckMembershipChangeResponse {})
    }

    /// Reads the changes of a check off the wire. Their sequence is
    /// not the owner's: each stands over what is stored.
    fn proposed(
        &self,
        stated: &[proto::EntityChange],
    ) -> Result<Vec<entity::EntityChange>, ServiceError> {
        if stated.len() > MAX_CHANGES {
            return Err(ServiceError::TooManyChanges { max: MAX_CHANGES });
        }
        stated
            .iter()
            .map(|change| {
                let change = proto::EntityChange {
                    sequence: i64::MAX,
                    ..change.clone()
                };
                entity_changes::parse(&self.engine, &change)
                    .map_err(|fault| ServiceError::Malformed(fault.to_string()))
            })
            .collect()
    }

    /// A guardrail that stands is loosened, or may be, by whom it is not
    /// certain to leave alone: where one of the parties may be under
    /// it, each of them holds the Owner's evidence (ADR-0473 decision
    /// 5). One on everybody asks nothing more.
    async fn loosening<R: Rules>(
        &self,
        deciding: &Deciding<'_, R>,
        existing: &Summary,
    ) -> Result<(), ServiceError> {
        let Deciding { principal, org, .. } = deciding;
        let (Some(parties), Some(grounds)) = (&deciding.parties, &deciding.grounds) else {
            return Ok(());
        };
        if existing.kind != BodyKind::Guardrail {
            return Ok(());
        }
        let active = grounds
            .policies
            .active(org)
            .await
            .map_err(Error::PolicyRead)?;
        let Some(guardrail) = active.guardrails.iter().find(|guardrail| {
            let id: &str = guardrail.id().as_ref();
            id == existing.grn
        }) else {
            return Ok(());
        };
        if on_everybody(guardrail, org)? {
            return Ok(());
        }
        let mut may = false;
        for (_, party) in parties.asked() {
            let party = entity_uid(party).map_err(Error::Evaluation)?;
            may = may
                || held_on(guardrail, &party, org, &grounds.entities)
                    .await?
                    .is_some();
        }
        if !may {
            return Ok(());
        }
        let asked_by = (!deciding.quiet).then_some(*principal);
        self.held_by_owners(asked_by, org, parties, grounds).await
    }

    /// Refuses unless each of the parties holds the Owner's evidence by
    /// role.
    async fn held_by_owners(
        &self,
        asked_by: Option<&Principal>,
        org: &OrgGrn,
        parties: &Parties<'_>,
        grounds: &Grounds,
    ) -> Result<(), ServiceError> {
        let action = evidence_of(Role::Owner);
        let roles_only = OnePass::new(RolesOnly(&grounds.policies));
        let without = self
            .denied(
                asked_by,
                org,
                parties,
                action,
                (&roles_only, &grounds.entities),
            )
            .await?;
        match without {
            None => Ok(()),
            Some(writer) => Err(ServiceError::WriterDenied { writer, action }),
        }
    }

    /// Settles whether the write may take `step` on a stored policy,
    /// its writer holding every role any version of it links.
    async fn changing<R: Rules>(
        &self,
        deciding: &mut Deciding<'_, R>,
        existing: &Summary,
        step: Step,
    ) -> Result<Option<PermitRight>, ServiceError> {
        let roles = deciding.roles_in(existing).await?;
        self.authorize(deciding, (existing.kind, step), (&existing.grn, &roles))
            .await
    }

    /// Retires every policy of the organization naming one of the
    /// entities (ADR-0192 decision 4). It is the platform's alone, which
    /// has decided the actor may take them away, so it evaluates
    /// nothing; each entity must be the organization's own, and each
    /// removal is recorded as the actor's. An `id_prefix` limits it to
    /// the policies whose identifier opens with it, and must be a
    /// slug's characters.
    pub(crate) async fn purge_policies(
        &self,
        principal: &Principal,
        request: &proto::PurgePoliciesRequest,
    ) -> Result<proto::PurgePoliciesResponse, ServiceError> {
        platform_only(principal, "a policy purge")?;
        let actor = request
            .actor
            .as_ref()
            .ok_or(ServiceError::Missing("actor"))?;
        let org = org_of(&request.org)?;
        if request.entities.is_empty() {
            return Err(ServiceError::Missing("entities"));
        }
        let entities = request
            .entities
            .iter()
            .map(|entity| entity_of(&org, Some(entity)))
            .collect::<Result<Vec<_>, _>>()?;
        let within = id_prefix_of("id_prefix", &request.id_prefix)?;
        let mut deciding = self
            .deciding(
                principal,
                &request.org,
                (Some(actor), request.bot.as_ref(), &request.askers),
                (change_of(&request.part_of_change)?, request.needs_carried),
            )
            .await?;
        let naming = deciding.write.naming_forbids(&entities, within).await?;
        // A guardrail goes only as whom the actor is may delete it.
        let spared = if request.keeps_naming {
            naming
        } else {
            for guardrail in &naming {
                self.deleting(&mut deciding, guardrail)
                    .await
                    .map_err(|refusal| refusal.naming(&guardrail.grn))?;
            }
            Vec::new()
        };
        let policies = deciding.write.purge(&entities, within, &spared).await?;
        Ok(proto::PurgePoliciesResponse { policies })
    }

    /// Whether an active permit or guardrail of the organization
    /// decides beside those under `except_id_prefix`. It is the
    /// platform's own question, so it evaluates nothing.
    pub(crate) async fn any_policy_decides(
        &self,
        principal: &Principal,
        request: &proto::AnyPolicyDecidesRequest,
    ) -> Result<proto::AnyPolicyDecidesResponse, ServiceError> {
        platform_only(principal, "whether any policy decides")?;
        let org = org_of(&request.org)?;
        let except = id_prefix_of("except_id_prefix", &request.except_id_prefix)?;
        let decides = self.store()?.any_decides(&org, except).await?;
        Ok(proto::AnyPolicyDecidesResponse { decides })
    }

    /// The active policies of the organization that name one entity of
    /// it, but for the platform's own. It is the platform's question of
    /// what a bot that left was given, so it evaluates nothing.
    pub(crate) async fn policies_naming(
        &self,
        principal: &Principal,
        request: &proto::PoliciesNamingRequest,
    ) -> Result<proto::PoliciesNamingResponse, ServiceError> {
        platform_only(principal, "which policies name an entity")?;
        let org = org_of(&request.org)?;
        let entity = entity_of(&org, request.entity.as_ref())?;
        let mut policies = Vec::new();
        for (summary, body) in self.store()?.naming(&org, &entity).await? {
            let content = body.content();
            let resource_only = match &content {
                Content::Permit(source) => {
                    let permit = Policy::parse(None, source)
                        .map_err(|cause| Error::Evaluation(cause.into()))?;
                    !names_principal(&permit, &entity)?
                }
                Content::Guardrail(_) | Content::RoleLink { .. } => false,
            };
            policies.push(proto::NamingPolicy {
                policy: Some(summary_of(&summary)),
                body: Some(body_to_proto(&content)),
                gives: self.given(&org, &content),
                resource_only,
            });
        }
        let guarded = self.guarded(&org, &request.parties).await?;
        Ok(proto::PoliciesNamingResponse { policies, guarded })
    }

    /// Whether an active guardrail somebody wrote, that is not on
    /// everybody, may be on one of `parties`.
    async fn guarded(
        &self,
        org: &OrgGrn,
        parties: &[proto::Subject],
    ) -> Result<bool, ServiceError> {
        if parties.is_empty() {
            return Ok(false);
        }
        let active = self.policies.active(org).await.map_err(Error::PolicyRead)?;
        for guardrail in &active.guardrails {
            let id: &str = guardrail.id().as_ref();
            if grant::reserved(org, id) || on_everybody(guardrail, org)? {
                continue;
            }
            for party in parties {
                let party = entity_uid(EntityRef {
                    entity_type: &party.r#type,
                    id: &party.id,
                })
                .map_err(Error::Evaluation)?;
                if held_on(guardrail, &party, org, &self.entities)
                    .await?
                    .is_some()
                {
                    return Ok(true);
                }
            }
        }
        Ok(false)
    }

    /// What a permit gives, as [`grant::gives`] tells it.
    fn given(&self, org: &OrgGrn, content: &Content) -> Vec<proto::Given> {
        if !matches!(content, Content::Permit(_)) {
            return Vec::new();
        }
        self.readings
            .of(&self.engine, org, content)
            .choices
            .as_ref()
            .and_then(|choices| grant::gives(&self.engine, choices))
            .unwrap_or_default()
            .into_iter()
            .map(|gift| proto::Given {
                action: gift.action,
                resource: Some(proto::EntityRef {
                    r#type: gift
                        .on
                        .r#type
                        .rsplit("::")
                        .next()
                        .unwrap_or_default()
                        .to_owned(),
                    id: gift.on.id,
                }),
                within: gift.within,
            })
            .collect()
    }

    pub(crate) async fn get_policy(
        &self,
        principal: &Principal,
        request: &proto::GetPolicyRequest,
    ) -> Result<proto::GetPolicyResponse, ServiceError> {
        let store = self.reachable(principal)?;
        let org = org_of(&request.org)?;
        let readers = self
            .readers(
                &org,
                request.writer.as_ref(),
                request.actor.as_ref(),
                &request.askers,
            )
            .await?;
        self.authorize_read(
            principal,
            &org,
            &readers,
            "iam:policy.read",
            (&self.policies, &self.entities),
        )
        .await?;
        let summary = store.get(&org, &request.policy).await?;
        let versions = store.versions(&org, &request.policy).await?;
        let reading = versions
            .iter()
            .find(|version| version.version == summary.default_version)
            .map(|version| {
                self.readings
                    .of(&self.engine, &org, &version.body.content())
            })
            .unwrap_or_default();
        Ok(proto::GetPolicyResponse {
            policy: Some(proto::PolicySummary {
                choices: reading.choices.map(choices_to),
                resource: reading.resource.unwrap_or_default(),
                ..summary_of(&summary)
            }),
            versions: versions
                .iter()
                .map(|version| proto::PolicyVersion {
                    version: version.version,
                    body: Some(body_to_proto(&version.body.content())),
                    created_by: version.created_by.clone(),
                    created_at: Some(at(version.created_at)),
                })
                .collect(),
        })
    }

    pub(crate) async fn list_policies(
        &self,
        principal: &Principal,
        request: &proto::ListPoliciesRequest,
    ) -> Result<proto::ListPoliciesResponse, ServiceError> {
        let store = self.reachable(principal)?;
        let org = org_of(&request.org)?;
        let readers = self
            .readers(
                &org,
                request.writer.as_ref(),
                request.actor.as_ref(),
                &request.askers,
            )
            .await?;
        self.authorize_read(
            principal,
            &org,
            &readers,
            "iam:policy.read",
            (&self.policies, &self.entities),
        )
        .await?;
        if !request.bodies {
            let policies = store.list(&org).await?;
            return Ok(proto::ListPoliciesResponse {
                policies: policies.iter().map(summary_of).collect(),
            });
        }
        let policies = store.list_with_bodies(&org).await?;
        Ok(listing(&self.engine, &self.readings, &org, &policies))
    }

    /// An organization's records of policy writes and denials, read for
    /// a reader holding `iam:audit.read` on it. A read is not recorded,
    /// and a denied one is, like any denial. A page is at most
    /// [`MAX_AUDIT_PAGE`] records.
    pub(crate) async fn list_audit_records(
        &self,
        principal: &Principal,
        request: &proto::ListAuditRecordsRequest,
    ) -> Result<proto::ListAuditRecordsResponse, ServiceError> {
        platform_only(principal, "an audit read")?;
        let recorder = self
            .recorder
            .as_ref()
            .ok_or(ServiceError::AuditUnavailable)?;
        let org = org_of(&request.org)?;
        let readers = self
            .readers(
                &org,
                request.writer.as_ref(),
                request.actor.as_ref(),
                &request.askers,
            )
            .await?;
        self.authorize_read(
            principal,
            &org,
            &readers,
            "iam:audit.read",
            (&self.policies, &self.entities),
        )
        .await?;
        let after = match request.page_token.as_str() {
            "" => None,
            token => Some(token.parse::<i64>().map_err(|_| {
                ServiceError::Malformed("page_token is not one this service gave".to_owned())
            })?),
        };
        let size = match i64::from(request.page_size) {
            size if size <= 0 => MAX_AUDIT_PAGE,
            size => size.min(MAX_AUDIT_PAGE),
        };
        let policy = Some(request.policy.as_str()).filter(|policy| !policy.is_empty());
        // A denial answered before this read is in the page when the
        // store keeps up; past the wait the page is what is stored.
        if !recorder.settled(SETTLE_WITHIN).await {
            tracing::warn!("an audit read did not wait out the queue of denials");
        }
        let page = recorder.list(org.as_str(), after, size, policy).await?;
        Ok(proto::ListAuditRecordsResponse {
            records: page.records.iter().map(audit_record_of).collect(),
            next_page_token: page.next.map(|id| id.to_string()).unwrap_or_default(),
        })
    }

    /// The store, for a caller the write RPCs are for: the platform.
    /// A scoped caller is refused whole, reads included.
    pub(crate) fn reachable(&self, principal: &Principal) -> Result<&PolicyStore, ServiceError> {
        platform_only(principal, "a policy write")?;
        self.store()
    }

    /// The policy a write names. Its parties are asked as readers first, so
    /// ones without `iam:policy.read` is told nothing of whether the
    /// policy exists or what kind it is. A write with no writer is the
    /// platform's own and is told what it names.
    async fn lookup<R: Rules>(
        &self,
        deciding: &mut Deciding<'_, R>,
        policy: &str,
    ) -> Result<Summary, ServiceError> {
        self.reads_rules(deciding).await?;
        Ok(deciding.write.get(policy).await?)
    }

    /// Refuses parties one of whom may not read the organization's
    /// rules.
    async fn reads_rules<R: Rules>(&self, deciding: &Deciding<'_, R>) -> Result<(), ServiceError> {
        let (Some(parties), Some(grounds)) = (&deciding.parties, &deciding.grounds) else {
            return Ok(());
        };
        let action = "iam:policy.read";
        let asked_by = (!deciding.quiet).then_some(deciding.principal);
        match self
            .denied(
                asked_by,
                &deciding.org,
                parties,
                action,
                (&grounds.policies, &grounds.entities),
            )
            .await?
        {
            None => Ok(()),
            Some(writer) => Err(ServiceError::WriterDenied { writer, action }),
        }
    }

    /// Settles whether `reverse` may be done to a rule, by all that the
    /// write it is asks (ADR-0473 decision 10), and gives the right to
    /// write a `permit` where it needs one. The list and the press ask
    /// here.
    async fn reversing<R: Rules>(
        &self,
        deciding: &mut Deciding<'_, R>,
        policy: &str,
        reverse: Reverse,
    ) -> Result<Option<PermitRight>, ServiceError> {
        let existing = self.lookup(deciding, policy).await?;
        let step = match reverse {
            Reverse::Deactivate => Step::Deactivate,
            Reverse::Activate => Step::Activate,
            Reverse::RollBack(_) => Step::RollBack,
        };
        let right = self.changing(deciding, &existing, step).await?;
        if step != Step::Activate {
            self.loosening(deciding, &existing).await?;
        }
        Ok(right)
    }

    pub(crate) async fn undo_write(
        &self,
        principal: &Principal,
        request: &proto::UndoWriteRequest,
    ) -> Result<proto::UndoWriteResponse, ServiceError> {
        let mut deciding = self
            .deciding(
                principal,
                &request.org,
                (
                    request.writer.as_ref(),
                    request.actor.as_ref(),
                    &request.askers,
                ),
                (None, request.needs_carried),
            )
            .await?;
        if deciding.parties.is_none() {
            return Err(ServiceError::NoWriter);
        }
        // Who changed a rule is told only to who may read rules.
        self.reads_rules(&deciding).await?;
        let org = deciding.org.as_str().to_owned();
        let answer = |result: proto::UndoResult| proto::UndoWriteResponse {
            result: result.into(),
            ..Default::default()
        };
        let told = |result: proto::UndoResult, by: audit::Later| proto::UndoWriteResponse {
            changed_by: by.subject.unwrap_or_default(),
            changed_actor: by.actor.unwrap_or_default(),
            changed_at: by.at.map(at),
            ..answer(result)
        };
        let (policy, reverse) =
            match audit::undoable(deciding.write.connection(), &org, request.id).await? {
                Undoable::Yes { policy, reverse } => (policy, reverse),
                Undoable::Never => return Ok(answer(proto::UndoResult::Never)),
                Undoable::Already(by) => return Ok(told(proto::UndoResult::Never, by)),
                Undoable::Changed(later) => return Ok(told(proto::UndoResult::Changed, later)),
                Undoable::Unknown => {
                    return Err(grant::Error::NotFound(request.id.to_string()).into());
                }
            };
        let right = self.reversing(&mut deciding, &policy, reverse).await?;
        let mut write = deciding.write;
        write.undoing(request.id);
        match (reverse, right) {
            (Reverse::Deactivate, _) => write.deactivate(&policy).await?,
            (Reverse::Activate, Some(right)) => write.activate_permit(&policy, &right).await?,
            (Reverse::Activate, None) => write.activate(&policy).await?,
            (Reverse::RollBack(version), Some(right)) => {
                write.roll_back_permit(&policy, version, &right).await?;
            }
            (Reverse::RollBack(version), None) => write.roll_back(&policy, version).await?,
        }
        Ok(answer(proto::UndoResult::Undone))
    }

    /// Leaves a line undoable only where the reader may do its reverse
    /// now, asked as the press asks it and recorded as no denial. It
    /// takes no lock and no turn of the writes, and where it cannot be
    /// settled no line is offered: the log is read all the same.
    async fn may_undo(
        &self,
        principal: &Principal,
        request: &proto::ListAccessRequest,
        records: &mut [audit::Record],
    ) {
        if !records.iter().any(|record| record.undoable) {
            return;
        }
        if let Err(error) = self.ask_undo(principal, request, records).await {
            tracing::warn!(%error, "whether a line is undone could not be settled");
            for record in records {
                record.undoable = false;
            }
        }
    }

    async fn ask_undo(
        &self,
        principal: &Principal,
        request: &proto::ListAccessRequest,
        records: &mut [audit::Record],
    ) -> Result<(), ServiceError> {
        let stores = self.stores()?;
        let org = org_of(&request.org)?;
        let Some(parties) = self.parties(
            &org,
            request.writer.as_ref(),
            request.actor.as_ref(),
            &request.askers,
        )?
        else {
            return Err(ServiceError::NoWriter);
        };
        let policies = stores.policies.active_policies(&org).await?;
        let mut named = parties.entities()?;
        named.push(
            entity_uid(EntityRef {
                entity_type: "Iam::Org",
                id: org.as_str(),
            })
            .map_err(Error::Evaluation)?,
        );
        let entities = stores
            .entities
            .hold(&named)
            .await
            .map_err(Error::EntityRead)?;
        Self::whose_bots(&parties, &entities).await?;
        let mut deciding = Deciding {
            principal,
            org: org.clone(),
            parties: Some(parties),
            grounds: Some(Grounds {
                policies: OnePass::new(ActiveOf {
                    org: org.clone(),
                    policies,
                }),
                entities,
            }),
            write: AsTheyStand {
                policies: stores.policies.clone(),
                org,
            },
            _turn: None,
            quiet: true,
        };
        for record in records.iter_mut().filter(|record| record.undoable) {
            let reverse = record
                .outcome
                .as_deref()
                .and_then(|outcome| audit::reverse_of(outcome, record.version_from));
            record.undoable = match (record.resource.as_deref(), reverse) {
                (Some(policy), Some(reverse)) => {
                    match self.reversing(&mut deciding, policy, reverse).await {
                        Ok(_) => true,
                        Err(refusal) if refused(&refusal) => false,
                        Err(error) => return Err(error),
                    }
                }
                _ => false,
            };
        }
        Ok(())
    }

    /// The body the request states, made through the checks only
    /// `grant` makes one by.
    fn body_of(
        &self,
        org: &OrgGrn,
        wanted: &proto::PolicyBody,
        right: Option<&PermitRight>,
        (writer, policy): (Option<&proto::Subject>, &str),
    ) -> Result<Body, ServiceError> {
        use proto::policy_body::Body as Wire;
        match wanted.body.as_ref().ok_or(ServiceError::Missing("body"))? {
            Wire::RoleLink(link) => {
                let (role, scope) = (role_of(link.role)?, scope_of(link.scope)?);
                Ok(Body::role_link(
                    &self.engine,
                    org,
                    role,
                    scope,
                    uid_of(link.principal.as_ref(), "principal")?,
                    uid_of(link.resource.as_ref(), "resource")?,
                )?)
            }
            Wire::Guardrail(source) => Ok(Body::guardrail(&self.engine, org, source)?),
            Wire::Permit(source) if writer.is_none() && grant::is_document_policy(org, policy) => {
                Ok(Body::document_permit(&self.engine, org, source)?)
            }
            Wire::Permit(source) => {
                let right = right.ok_or(ServiceError::NoWriter)?;
                Ok(Body::permit(&self.engine, right, source)?)
            }
        }
    }
}

impl<R: Rules> Deciding<'_, R> {
    /// Who the write is recorded as: its writer, or the calling service
    /// for a write from a membership.
    fn author(&self) -> String {
        self.parties
            .as_ref()
            .map_or_else(|| self.principal.sub(), |parties| parties.writer.id.clone())
    }

    /// Refuses the platform's write with no writer, an activation or
    /// a removal, of a policy under a reserved identifier whose every
    /// version is not the link that identifier names: the platform
    /// then makes effective or removes only what it wrote. A writer's
    /// own write under such an identifier is refused by `authorize`.
    async fn is_its_link(&mut self, policy: &Summary) -> Result<(), ServiceError> {
        if self.parties.is_some() || !grant::reserved(&self.org, &policy.grn) {
            return Ok(());
        }
        for stored in self.write.versions(&policy.grn).await? {
            let content = stored.body.content();
            if !grant::names_link(&self.org, &policy.grn, &content)
                && !grant::names_document_policy(&self.org, &policy.grn, &content)
            {
                return Err(ServiceError::Reserved(policy.grn.clone()));
            }
        }
        Ok(())
    }

    /// Every role any version of a link policy names. Another kind
    /// names none.
    async fn roles_in(&mut self, policy: &Summary) -> Result<Vec<Role>, ServiceError> {
        if policy.kind != BodyKind::RoleLink {
            return Ok(Vec::new());
        }
        let mut roles = Vec::new();
        for stored in self.write.versions(&policy.grn).await? {
            if let Content::RoleLink { role, .. } = stored.body.content()
                && !roles.contains(&role)
            {
                roles.push(role);
            }
        }
        Ok(roles)
    }
}

impl<P: PolicySource + Sync, E: EntitySource + Sync> Service<P, E> {
    /// The records an organization's access log is made of, read for a
    /// reader holding `iam:audit.read` on it, of the bot reading for
    /// them and of who asked it too. A page is at most [`MAX_AUDIT_PAGE`] lines and one
    /// more, which says whether another follows.
    pub(crate) async fn list_access(
        &self,
        principal: &Principal,
        request: &proto::ListAccessRequest,
    ) -> Result<proto::ListAccessResponse, ServiceError> {
        platform_only(principal, "an audit read")?;
        let recorder = self
            .recorder
            .as_ref()
            .ok_or(ServiceError::AuditUnavailable)?;
        let org = org_of(&request.org)?;
        let readers = self
            .readers(
                &org,
                request.writer.as_ref(),
                request.actor.as_ref(),
                &request.askers,
            )
            .await?;
        self.authorize_read(
            principal,
            &org,
            &readers,
            "iam:audit.read",
            (&self.policies, &self.entities),
        )
        .await?;
        let limit = i64::from(request.limit);
        if !(1..=MAX_AUDIT_PAGE + 1).contains(&limit) {
            return Err(ServiceError::Malformed(format!(
                "limit is {limit}, which is not from 1 to {}",
                MAX_AUDIT_PAGE + 1
            )));
        }
        let who_kind = match proto::AccessWhoKind::try_from(request.who_kind) {
            Ok(proto::AccessWhoKind::Unspecified) => audit::WhoKind::Any,
            Ok(proto::AccessWhoKind::Person) => audit::WhoKind::Person,
            Ok(proto::AccessWhoKind::Bot) => audit::WhoKind::Bot,
            Err(_) => {
                return Err(ServiceError::Malformed("who_kind is no kind".to_owned()));
            }
        };
        bounded_by_access_limits(request)?;
        let before = match &request.before {
            None => None,
            Some(position) => {
                if position.id <= 0 {
                    return Err(ServiceError::Malformed(
                        "before.id is not a record's ID".to_owned(),
                    ));
                }
                Some(audit::Position {
                    at: instant_of("before.at", position.at.as_ref())?
                        .ok_or(ServiceError::Missing("before.at"))?,
                    id: position.id,
                })
            }
        };
        let from = instant_of("from", request.from.as_ref())?;
        let to = instant_of("to", request.to.as_ref())?;
        // A denial still queued is in no page, so a read that did not
        // wait them out does not pass for a whole one.
        let settled = recorder.settled(SETTLE_WITHIN).await;
        let mut read = recorder
            .access(&audit::Access {
                org: org.as_str(),
                who: &request.who,
                who_kind,
                search: request.search.as_ref().map(|search| audit::Search {
                    grns: &search.grns,
                    name: &search.name,
                }),
                writes: request.writes,
                denials: request.denials,
                actions: &request.actions,
                from,
                to,
                automatic: request.automatic,
                count_automatic: request.count_automatic,
                before,
                limit,
                reserved: &grant::RESERVED_PREFIXES,
            })
            .await?;
        self.may_undo(principal, request, &mut read.records).await;
        Ok(proto::ListAccessResponse {
            records: read.records.iter().map(audit_record_of).collect(),
            denials_incomplete: read.denials_incomplete || (request.denials && !settled),
            automatic_count: read.automatic.unwrap_or_default(),
        })
    }
}

/// Whether an error is a refusal of the reader, not a failure to ask.
fn refused(error: &ServiceError) -> bool {
    matches!(
        crate::status::to_status(error).code(),
        tonic::Code::PermissionDenied | tonic::Code::NotFound | tonic::Code::FailedPrecondition
    )
}

/// The values of an access read that are bounded: the people and bots
/// asked for, what a search found and the actions.
fn bounded_by_access_limits(request: &proto::ListAccessRequest) -> Result<(), ServiceError> {
    let search = request.search.as_ref();
    let found = search.map_or(&[][..], |search| &search.grns);
    let grns = || request.who.iter().chain(found);
    let over = if request.who.len() > MAX_ACCESS_WHO {
        "who holds too many"
    } else if found.len() > MAX_ACCESS_FOUND {
        "search.grns holds too many"
    } else if request.actions.len() > MAX_ACCESS_ACTIONS {
        "actions holds too many"
    } else if search.is_some_and(|search| search.name.chars().count() > MAX_ACCESS_NAME) {
        "search.name is too long"
    } else if grns()
        .chain(&request.actions)
        .any(|value| value.len() > audit::MAX_FIELD_BYTES)
    {
        "a GRN or an action is too long"
    } else {
        return Ok(());
    };
    Err(ServiceError::Malformed(over.to_owned()))
}

/// A `Timestamp` as microseconds since the epoch, refused outside the
/// years 1 to 9999 a `Timestamp` holds.
fn instant_of(
    field: &str,
    time: Option<&prost_types::Timestamp>,
) -> Result<Option<i64>, ServiceError> {
    if let Some(time) = time
        && !((-62_135_596_800..=253_402_300_799).contains(&time.seconds)
            && (0..1_000_000_000).contains(&time.nanos))
    {
        return Err(ServiceError::Malformed(format!("{field} is no time")));
    }
    Ok(micros_of(time))
}

/// The most people and bots one access read asks for.
const MAX_ACCESS_WHO: usize = 20;

/// The most GRNs a search of the access log gives.
const MAX_ACCESS_FOUND: usize = 50;

/// The most actions one access read asks for, above the number the
/// schema has.
const MAX_ACCESS_ACTIONS: usize = 500;

/// The most characters of a name an access read searches for.
const MAX_ACCESS_NAME: usize = 100;

/// The most records one page of the audit read holds.
const MAX_AUDIT_PAGE: i64 = 100;

/// How long the audit read waits for the denials queued before it to
/// be recorded.
const SETTLE_WITHIN: std::time::Duration = std::time::Duration::from_secs(2);

/// Refuses a scoped caller whole: what is asked is the platform's.
pub(crate) fn platform_only(principal: &Principal, what: &'static str) -> Result<(), ServiceError> {
    if principal.caller().is_none_or(Caller::scoped) {
        return Err(ServiceError::OutOfScope(what));
    }
    Ok(())
}

/// A time held as microseconds since the epoch.
pub(crate) fn at(micros: i64) -> prost_types::Timestamp {
    prost_types::Timestamp {
        seconds: micros.div_euclid(1_000_000),
        nanos: i32::try_from(micros.rem_euclid(1_000_000) * 1000).unwrap_or(0),
    }
}

/// A `Timestamp` as microseconds since the epoch.
fn micros_of(time: Option<&prost_types::Timestamp>) -> Option<i64> {
    time.map(|time| {
        time.seconds
            .saturating_mul(1_000_000)
            .saturating_add(i64::from(time.nanos) / 1000)
    })
}

/// A record as the contract carries it: a time is a `Timestamp`, and
/// what a record does not hold is empty or zero.
pub(crate) fn audit_record_of(record: &audit::Record) -> proto::AuditRecord {
    proto::AuditRecord {
        id: record.id,
        kind: match record.kind {
            audit::Kind::Write => proto::AuditRecordKind::Write,
            audit::Kind::Denial => proto::AuditRecordKind::Denial,
            audit::Kind::DenialOverflow => proto::AuditRecordKind::DenialOverflow,
            audit::Kind::Trial => proto::AuditRecordKind::Trial,
        }
        .into(),
        first_at: Some(at(record.first_at)),
        last_at: Some(at(record.last_at)),
        count: record.count,
        service: record.service.clone().unwrap_or_default(),
        subject: record.subject.clone().unwrap_or_default(),
        actor: record.actor.clone().unwrap_or_default(),
        action: record.action.clone().unwrap_or_default(),
        resource: record.resource.clone().unwrap_or_default(),
        outcome: record.outcome.clone().unwrap_or_default(),
        policy_ids: record.policy_ids.clone(),
        version_from: record.version_from.unwrap_or_default(),
        version_to: record.version_to.unwrap_or_default(),
        name_from: record.name_from.clone().unwrap_or_default(),
        name_to: record.name_to.clone().unwrap_or_default(),
        askers: record.askers.clone(),
        part_of_change: record
            .part_of_change
            .map(|number| number.to_string())
            .unwrap_or_default(),
        day: record
            .day
            .map(|seconds| prost_types::Timestamp { seconds, nanos: 0 }),
        trial: record.trial.as_ref().map(|trial| proto::AuditTrial {
            by: trial.by.clone(),
            now: crate::policy_trial::decision_of(trial.now).into(),
            applied: crate::policy_trial::decision_of(trial.applied).into(),
        }),
        undoable: record.undoable,
        undone_by: record.undone_by.as_ref().map(tied_of),
        undoes: record.undoes.as_ref().map(tied_of),
    }
}

fn tied_of(tied: &audit::Tied) -> proto::AuditTied {
    proto::AuditTied {
        id: tied.id,
        subject: tied.subject.clone().unwrap_or_default(),
        actor: tied.actor.clone().unwrap_or_default(),
        at: Some(at(tied.at)),
        outcome: tied.outcome.clone(),
        version_from: tied.version_from.unwrap_or_default(),
        version_to: tied.version_to.unwrap_or_default(),
    }
}

/// The organization a request names: `grn:root/iam/org/<slug>`.
pub(crate) fn org_of(grn: &str) -> Result<OrgGrn, ServiceError> {
    let org = OrgGrn::new(grn);
    if org.as_str() == format!("grn:root/iam/org/{}", org.slug()) && is_slug(org.slug()) {
        return Ok(org);
    }
    Err(ServiceError::Malformed(format!(
        "{grn} is not an organization's GRN"
    )))
}

fn kind_of(body: &proto::PolicyBody) -> Result<BodyKind, ServiceError> {
    use proto::policy_body::Body as Wire;
    Ok(
        match body.body.as_ref().ok_or(ServiceError::Missing("body"))? {
            Wire::RoleLink(_) => BodyKind::RoleLink,
            Wire::Guardrail(_) => BodyKind::Guardrail,
            Wire::Permit(_) => BodyKind::Permit,
        },
    )
}

/// The role a link body grants, which a writer must hold.
fn roles_of(body: &proto::PolicyBody) -> Result<Vec<Role>, ServiceError> {
    use proto::policy_body::Body as Wire;
    match body.body.as_ref() {
        Some(Wire::RoleLink(link)) => Ok(vec![role_of(link.role)?]),
        _ => Ok(Vec::new()),
    }
}

fn role_of(wire: i32) -> Result<Role, ServiceError> {
    match proto::Role::try_from(wire) {
        Ok(proto::Role::Owner) => Ok(Role::Owner),
        Ok(proto::Role::Admin) => Ok(Role::Admin),
        Ok(proto::Role::Member) => Ok(Role::Member),
        Ok(proto::Role::Worker) => Ok(Role::Worker),
        Ok(proto::Role::Unspecified) | Err(_) => Err(ServiceError::Missing("role")),
    }
}

fn scope_of(wire: i32) -> Result<RoleScope, ServiceError> {
    match proto::RoleScope::try_from(wire) {
        Ok(proto::RoleScope::Organization) => Ok(RoleScope::Organization),
        Ok(proto::RoleScope::TeamOrProject) => Ok(RoleScope::TeamOrProject),
        Ok(proto::RoleScope::Bot) => Ok(RoleScope::Bot),
        Ok(proto::RoleScope::Unspecified) | Err(_) => Err(ServiceError::Missing("scope")),
    }
}

/// An entity a request names, which must be the organization's own.
fn entity_of(org: &OrgGrn, named: Option<&proto::EntityRef>) -> Result<EntityUid, ServiceError> {
    let uid = uid_of(named, "entity")?;
    if org.names(&uid) {
        return Ok(uid);
    }
    Err(ServiceError::Malformed(format!(
        "{uid} is not an entity of {}",
        org.as_str()
    )))
}

fn uid_of(
    entity: Option<&proto::EntityRef>,
    what: &'static str,
) -> Result<EntityUid, ServiceError> {
    let entity = entity.ok_or(ServiceError::Missing(what))?;
    let name = EntityTypeName::from_str(&entity.r#type)
        .map_err(|error| ServiceError::Malformed(error.to_string()))?;
    Ok(EntityUid::from_type_name_and_id(
        name,
        EntityId::new(&entity.id),
    ))
}

/// The identifier prefix a request's `field` names, `None` where it is
/// not set. It must be a slug's characters.
fn id_prefix_of<'a>(field: &str, prefix: &'a str) -> Result<Option<&'a str>, ServiceError> {
    match prefix {
        "" => Ok(None),
        prefix if is_slug(prefix) => Ok(Some(prefix)),
        prefix => Err(ServiceError::Malformed(format!(
            "{field} {prefix:?} is not a slug's characters"
        ))),
    }
}

pub(crate) fn summary_of(summary: &Summary) -> proto::PolicySummary {
    proto::PolicySummary {
        policy: summary.grn.clone(),
        name: summary.name.clone(),
        status: match summary.status {
            Status::Draft => proto::PolicyStatus::Draft,
            Status::Active => proto::PolicyStatus::Active,
        }
        .into(),
        default_version: summary.default_version,
        kind: match summary.kind {
            BodyKind::RoleLink => proto::PolicyKind::RoleLink,
            BodyKind::Guardrail => proto::PolicyKind::Guardrail,
            BodyKind::Permit => proto::PolicyKind::Permit,
        }
        .into(),
        ..proto::PolicySummary::default()
    }
}

/// A policy as the list carries it. Its writer is named only where a
/// subject wrote the default version, not the calling service.
/// The most bytes a listing with bodies grows to. A gRPC client takes
/// 4 MiB unless told otherwise.
const LISTING_ROOM: usize = 3 * 1024 * 1024;

/// A listing with bodies. Each text is read for the resource it names,
/// whether or not the answer holds its body. Then, while the answer has
/// room, each policy gets its body with its choices, after those each
/// document's access policy, of which there are as many as pages and
/// shares, gets its choices alone, and last one that has no choices
/// gets its body, which the caller reads for what it says. A body is
/// never added without the choices it has, which would say it is written
/// as code.
fn listing(
    engine: &Engine,
    readings: &Readings,
    org: &OrgGrn,
    listed: &[Listed],
) -> proto::ListPoliciesResponse {
    let mut response = proto::ListPoliciesResponse {
        policies: listed.iter().map(listed_of).collect(),
    };
    let (mut others, mut documents, mut unsaid) = (Vec::new(), Vec::new(), Vec::new());
    for (policy, stored) in response.policies.iter_mut().zip(listed) {
        let content = stored.body.content();
        let reading = readings.of(engine, org, &content);
        policy.resource = reading.resource.unwrap_or_default();
        let choices = reading.choices.map(choices_to);
        if !names_document_policy(org, &stored.summary.grn, &content) {
            others.push((policy, Some(body_to_proto(&content)), choices));
        } else if choices.is_some() {
            documents.push((policy, None, choices));
        } else {
            unsaid.push((policy, Some(body_to_proto(&content)), None));
        }
    }
    // What the resources and the rest of each summary take.
    let mut size: usize = others
        .iter()
        .chain(&documents)
        .chain(&unsaid)
        .map(|(policy, ..)| policy.encoded_len() + 8)
        .sum();
    for (policy, body, choices) in others.into_iter().chain(documents).chain(unsaid) {
        // Each field's tag and lengths, its own and the policy's.
        let added = body.as_ref().map_or(0, |body| body.encoded_len() + 8)
            + choices
                .as_ref()
                .map_or(0, |choices| choices.encoded_len() + 8);
        if size + added <= LISTING_ROOM {
            size += added;
            policy.body = body;
            policy.choices = choices;
        }
    }
    response
}

fn listed_of(listed: &Listed) -> proto::PolicySummary {
    let writer = Some(&listed.updated_by).filter(|by| by.starts_with("grn:"));
    proto::PolicySummary {
        updated_at: Some(at(listed.updated_at)),
        updated_by: writer.cloned().unwrap_or_default(),
        ..summary_of(&listed.summary)
    }
}

pub(crate) fn body_to_proto(content: &Content) -> proto::PolicyBody {
    use proto::policy_body::Body as Wire;
    let entity = |(r#type, id): &(String, String)| proto::EntityRef {
        r#type: r#type.clone(),
        id: id.clone(),
    };
    proto::PolicyBody {
        body: Some(match content {
            Content::RoleLink {
                role,
                scope,
                principal,
                resource,
            } => Wire::RoleLink(proto::RoleLink {
                role: match role {
                    Role::Owner => proto::Role::Owner,
                    Role::Admin => proto::Role::Admin,
                    Role::Member => proto::Role::Member,
                    Role::Worker => proto::Role::Worker,
                }
                .into(),
                scope: match scope {
                    RoleScope::Organization => proto::RoleScope::Organization,
                    RoleScope::TeamOrProject => proto::RoleScope::TeamOrProject,
                    RoleScope::Bot => proto::RoleScope::Bot,
                }
                .into(),
                principal: Some(entity(principal)),
                resource: Some(entity(resource)),
            }),
            Content::Guardrail(source) => Wire::Guardrail(source.clone()),
            Content::Permit(source) => Wire::Permit(source.clone()),
        }),
    }
}
