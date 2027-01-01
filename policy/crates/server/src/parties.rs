//! Who makes a call on an organization's policies: the writer, the bot
//! that acts for them and who the bot was asked by, each of whom is
//! asked what the call asks (ADR-0473 decisions 2 and 17).

use std::fmt;

use cedar_policy::EntityUid;
use decision::{
    Decision, EntityRef, EntitySource, Error, Evaluation, OrgGrn, Outcome, PolicySource, entity_uid,
};
use grant::PermitRight;

use crate::caller::Principal;
use crate::policy_service::{Acting, Service, bot_named};
use crate::proto;
use crate::status::ServiceError;

/// The most who may stand behind one call, as many as a record keeps.
pub(crate) const MAX_ASKERS: usize = 20;

/// The action a `permit`'s write asks as a right.
pub(crate) const PERMIT_WRITE: &str = "iam:permit.write";

const USER: &str = "Iam::User";
const BOT: &str = "Iam::Bot";
const ORG: &str = "Iam::Org";

/// Who makes a call on an organization's policies.
#[derive(Debug, Clone)]
pub(crate) struct Parties<'a> {
    pub(crate) writer: &'a proto::Subject,
    bot: Option<&'a str>,
    /// Each once, in the order of their GRNs.
    askers: Vec<&'a proto::Subject>,
}

/// Of whom a call is refused. One who asked is not told from another.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Party {
    /// The writer, by GRN.
    Writer(String),
    Bot,
    Asker,
}

impl fmt::Display for Party {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Writer(writer) => f.write_str(writer),
            Self::Bot => f.write_str("the bot"),
            Self::Asker => f.write_str("one who asked the bot"),
        }
    }
}

fn named(subject: &proto::Subject) -> EntityRef<'_> {
    EntityRef {
        entity_type: &subject.r#type,
        id: &subject.id,
    }
}

impl<'a> Parties<'a> {
    /// Everybody the call is asked of. An organization that writes is
    /// held to its own policies alone, which naming it did, and holds
    /// no role to be asked of (ADR-0367).
    pub(crate) fn asked(&self) -> impl Iterator<Item = (Party, EntityRef<'a>)> + '_ {
        let writer = (self.writer.r#type != ORG)
            .then(|| (Party::Writer(self.writer.id.clone()), named(self.writer)));
        let bot = self.bot.map(|bot| (Party::Bot, bot_named(bot)));
        let askers = self.askers.iter().map(|asker| (Party::Asker, named(asker)));
        writer.into_iter().chain(bot).chain(askers)
    }

    /// Who acted for the writer, as a record names them.
    pub(crate) fn acting(&self) -> Acting {
        Acting {
            bot: self.bot.map(str::to_owned),
            askers: self.askers.iter().map(|asker| asker.id.clone()).collect(),
        }
    }

    /// Who did it: the bot, where one acts.
    pub(crate) fn doer(&self) -> &str {
        self.bot.unwrap_or(&self.writer.id)
    }

    /// Everybody the call names, whose entities are read for it.
    pub(crate) fn entities(&self) -> Result<Vec<EntityUid>, ServiceError> {
        [named(self.writer)]
            .into_iter()
            .chain(self.bot.map(bot_named))
            .chain(self.askers.iter().map(|asker| named(asker)))
            .map(|entity| {
                entity_uid(entity).map_err(|cause| ServiceError::from(Error::Evaluation(cause)))
            })
            .collect()
    }
}

impl<P, E> Service<P, E> {
    /// Who makes a call on `org`'s policies, none where it names no
    /// writer. A bot is one this service can name, those it was asked by
    /// are at most [`MAX_ASKERS`] people and other bots, and an
    /// organization writes only for its bot that a person asked. Nothing
    /// is read: [`Self::whose_bots`] holds each bot to its owner.
    pub(crate) fn parties<'a>(
        &self,
        org: &OrgGrn,
        writer: Option<&'a proto::Subject>,
        actor: Option<&'a proto::Actor>,
        askers: &'a [proto::Subject],
    ) -> Result<Option<Parties<'a>>, ServiceError> {
        let malformed = |what: &str| ServiceError::Malformed(what.to_owned());
        let bot = self.bot(actor)?;
        if bot.is_none() && !askers.is_empty() {
            return Err(malformed("askers are named and no actor is"));
        }
        if askers.len() > MAX_ASKERS {
            return Err(malformed("askers holds too many"));
        }
        for asker in askers {
            if asker.r#type != USER && asker.r#type != BOT {
                return Err(malformed("an asker is neither a user nor a bot"));
            }
            if asker.id.len() > audit::MAX_FIELD_BYTES {
                return Err(malformed("an asker's GRN is too long"));
            }
            if asker.r#type == BOT && bot == Some(asker.id.as_str()) {
                return Err(malformed("the bot that acts is named as an asker"));
            }
        }
        let Some(writer) = writer else {
            if bot.is_some() {
                return Err(ServiceError::NoWriter);
            }
            return Ok(None);
        };
        if writer.r#type == ORG {
            if writer.id != org.as_str() {
                return Err(ServiceError::OutOfScope("another organization's bot"));
            }
            // Askers are named only beside an actor, as above.
            if !askers.iter().any(|asker| asker.r#type == USER) {
                return Err(malformed(
                    "an organization writes only for its bot, named as the actor, with a person among its askers",
                ));
            }
        }
        let mut askers: Vec<_> = askers.iter().collect();
        askers.sort_by(|a, b| (&a.id, &a.r#type).cmp(&(&b.id, &b.r#type)));
        askers.dedup();
        Ok(Some(Parties {
            writer,
            bot,
            askers,
        }))
    }
}

impl<P: PolicySource + Sync, E: EntitySource + Sync> Service<P, E> {
    /// Who reads `org`'s policies or records, whose bot is theirs.
    pub(crate) async fn readers<'a>(
        &self,
        org: &OrgGrn,
        writer: Option<&'a proto::Subject>,
        actor: Option<&'a proto::Actor>,
        askers: &'a [proto::Subject],
    ) -> Result<Parties<'a>, ServiceError> {
        let parties = self
            .parties(org, writer, actor, askers)?
            .ok_or(ServiceError::NoWriter)?;
        Self::whose_bots(&parties, &self.entities).await?;
        Ok(parties)
    }

    /// Refuses a call whose bot is not its writer's, as a question whose
    /// actor is not its subject's is refused, and one that names a bot
    /// among the askers and not whom that bot acts for (ADR-0475 decision
    /// 6). An organization's own bot acts for no person.
    pub(crate) async fn whose_bots(
        parties: &Parties<'_>,
        entities: &impl EntitySource,
    ) -> Result<(), ServiceError> {
        let writer = named(parties.writer);
        if let Some(bot) = parties.bot {
            Self::check_owner(entities, &writer, bot).await?;
        }
        for asker in parties.askers.iter().filter(|asker| asker.r#type == BOT) {
            let acts_for = Self::acts_for(entities, &writer, &asker.id).await?;
            let stated = acts_for.is_some_and(|(of, id)| {
                of == ORG
                    || parties
                        .askers
                        .iter()
                        .any(|asker| asker.r#type == of && asker.id == id)
            });
            if !stated {
                return Err(ServiceError::Malformed(
                    "a bot among the askers is named without whom it acts for".to_owned(),
                ));
            }
        }
        Ok(())
    }

    /// Asks `action` on the organization of each of the parties, and
    /// answers of whom it is denied, the first in the order they are
    /// asked. A denial is recorded where `asked_by` names the caller:
    /// the evidence that a role is held is the service's own probe, and
    /// is not.
    pub(crate) async fn denied(
        &self,
        asked_by: Option<&Principal>,
        org: &OrgGrn,
        parties: &Parties<'_>,
        action: &str,
        (policies, entities): (&impl PolicySource, &impl EntitySource),
    ) -> Result<Option<Party>, ServiceError> {
        for (party, subject) in parties.asked() {
            let asked = on_org(subject, action, org);
            let decision = match self.engine.evaluate(policies, entities, &asked).await {
                // What no bot can be asked is denied to one, and to a
                // person who asked as they would be themselves.
                Err(Error::PrincipalNotApplicable(_)) if party != writer_of(parties) => None,
                decision => Some(decision?),
            };
            let policies = match &decision {
                Some(Decision {
                    outcome: Outcome::Allow,
                    ..
                }) => continue,
                Some(decision) => Self::deciding_policies(decision),
                None => Vec::new(),
            };
            if let Some(principal) = asked_by {
                self.record_denial(
                    principal,
                    (&parties.writer.id, action, org.as_str()),
                    &parties.acting(),
                    &policies,
                );
            }
            return Ok(Some(party));
        }
        Ok(None)
    }

    /// The right to write a `permit` on `org`, asked of each of the
    /// parties. A denial is recorded as one of `action` where `asked_by`
    /// names the caller.
    pub(crate) async fn permit_right(
        &self,
        asked_by: Option<&Principal>,
        org: &OrgGrn,
        parties: &Parties<'_>,
        action: &'static str,
        (policies, entities): (&impl PolicySource, &impl EntitySource),
    ) -> Result<PermitRight, ServiceError> {
        let asked: Vec<_> = parties.asked().collect();
        let subjects: Vec<_> = asked.iter().map(|(_, subject)| *subject).collect();
        let refused = match PermitRight::ask_each(
            &self.engine,
            policies,
            entities,
            org,
            &parties.writer.id,
            &subjects,
        )
        .await
        {
            Err(grant::Error::PermitDenied { writer, decision }) => (writer, decision),
            right => return Ok(right?),
        };
        let (denied, decision) = refused;
        if let Some(principal) = asked_by {
            self.record_denial(
                principal,
                (&parties.writer.id, action, org.as_str()),
                &parties.acting(),
                &Self::deciding_policies(&decision),
            );
        }
        let party = asked
            .into_iter()
            .find(|(_, subject)| subject.id == denied)
            .map_or(Party::Asker, |(party, _)| party);
        Err(match party {
            Party::Writer(writer) => grant::Error::PermitDenied { writer, decision }.into(),
            party => ServiceError::WriterDenied {
                writer: party,
                action,
            },
        })
    }

    /// Refuses parties one of whom is denied `action` on the
    /// organization, and records the denial.
    pub(crate) async fn authorize_read(
        &self,
        principal: &Principal,
        org: &OrgGrn,
        parties: &Parties<'_>,
        action: &'static str,
        sources: (&impl PolicySource, &impl EntitySource),
    ) -> Result<(), ServiceError> {
        match self
            .denied(Some(principal), org, parties, action, sources)
            .await?
        {
            None => Ok(()),
            Some(writer) => Err(ServiceError::WriterDenied { writer, action }),
        }
    }

    /// Refuses parties one of whom is not allowed `action` on the
    /// organization. The refusal is not recorded.
    pub(crate) async fn holds(
        &self,
        org: &OrgGrn,
        parties: &Parties<'_>,
        action: &'static str,
    ) -> Result<(), ServiceError> {
        let sources = (&self.policies, &self.entities);
        match self.denied(None, org, parties, action, sources).await? {
            None => Ok(()),
            Some(writer) => Err(ServiceError::WriterDenied { writer, action }),
        }
    }

    /// Whether every one of the parties is allowed `action` on the
    /// organization.
    pub(crate) async fn all_hold(
        &self,
        org: &OrgGrn,
        parties: &Parties<'_>,
        action: &str,
    ) -> Result<bool, ServiceError> {
        let sources = (&self.policies, &self.entities);
        Ok(self
            .denied(None, org, parties, action, sources)
            .await?
            .is_none())
    }
}

fn writer_of(parties: &Parties<'_>) -> Party {
    Party::Writer(parties.writer.id.clone())
}

/// The question whether `subject` may take `action` on `org`.
pub(crate) fn on_org<'a>(
    subject: EntityRef<'a>,
    action: &'a str,
    org: &'a OrgGrn,
) -> Evaluation<'a> {
    Evaluation {
        subject,
        action,
        resource: EntityRef {
            entity_type: ORG,
            id: org.as_str(),
        },
        context: serde_json::json!({}),
    }
}
