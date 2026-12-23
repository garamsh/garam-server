//! Cedar's symbolic analysis of the system tier (ADR-0130 §5): each
//! property below is proved by cvc5 for every request and every entity
//! store the schema admits, not for the fixture's. It holds of a link
//! of each template, so it covers an organization's links as far as a
//! link differs only in the entities it names. `cedar-policy-symcc`
//! 0.9 compiles no linked policy, so a link is read here as the
//! static policy its template renders, and a test below holds the two
//! together. It says nothing of what the store holds, or of a request
//! the schema refuses: those are `tests/` beside this file.
//! `make -C policy suites` runs it.

#![cfg(test)]

mod fixture;

use cedar_policy::{
    Authorizer, Decision, EntityUid, Policy, PolicyId, PolicySet, RequestEnv, Schema,
};
use cedar_policy_symcc::solver::LocalSolver;
use cedar_policy_symcc::{CedarSymCompiler, CompiledPolicy, CompiledPolicySet, CompiledSchema};
use decision::{Role, RoleScope};
use fixture::{ACME, BOT, ENG, KIM, LEE, Named, OPERATOR, OUTSIDER, World, link, policy, uid};

type Compiler = CedarSymCompiler<LocalSolver>;

const EVERYTHING: &str = "permit (principal, action, resource);";
const MEMBERS_ONLY: &str =
    "permit (principal, action, resource) when { principal in resource.org.members };";
/// The operations a hosted operator may hold (migration 000072).
const DELEGABLE: [&str; 10] = [
    "iam:bot.create",
    "iam:bot.configure",
    "iam:bot.activate",
    "iam:bot.recover",
    "iam:bot-template.read",
    "iam:bot-template.publish",
    "iam:execution-profile.read",
    "iam:bot.execution-read",
    "iam:operator.read",
    "iam:bot.replace",
];
/// ADR-0137's rejected first draft of tenant isolation.
const CONTAINMENT: &str =
    "forbid (principal, action, resource) unless { principal in resource.org };";
const ROLES: [Role; 3] = [Role::Member, Role::Admin, Role::Owner];

const ROLE_PAIRS: [(Role, Role); 2] = [(Role::Member, Role::Admin), (Role::Admin, Role::Owner)];

fn compiler() -> Compiler {
    CedarSymCompiler::new(LocalSolver::cvc5().expect("CVC5 names cvc5")).expect("cvc5 starts")
}

fn set(sources: &[&str]) -> PolicySet {
    let mut policies = PolicySet::new();
    for (index, source) in sources.iter().enumerate() {
        let id = PolicyId::new(format!("policy{index}"));
        policies
            .add(Policy::parse(Some(id), *source).expect("the policy parses"))
            .expect("the id is free");
    }
    policies
}

/// What a link of `role` holds: its template with both slots filled.
fn rendered(world: &World, role: Role, scope: RoleScope, who: Named, what: Named) -> Policy {
    let scope_name = match scope {
        RoleScope::Organization => "org",
        RoleScope::TeamOrProject => "scoped",
        RoleScope::Bot => "bot",
    };
    let role_name = format!("{role:?}").to_lowercase();
    let template = world
        .compose(&[], &[])
        .policy_set()
        .template(&PolicyId::new(format!("role-{scope_name}-{role_name}")))
        .expect("the tier holds the template")
        .to_string()
        .replace("?principal", &uid(who).to_string())
        .replace("?resource", &uid(what).to_string());
    let id = format!("{scope_name}-{role_name}");
    Policy::parse(Some(PolicyId::new(id)), template).expect("the rendered link parses")
}

/// A link of every template an organization's roles are drawn from.
fn every_organization_link(world: &World) -> Vec<Policy> {
    ROLES
        .into_iter()
        .flat_map(|role| {
            [
                rendered(world, role, RoleScope::Organization, ENG, ACME),
                rendered(world, role, RoleScope::TeamOrProject, LEE, ENG),
            ]
        })
        .collect()
}

/// A link of every template, as an organization's links reach a
/// composition: its roles', a bot's worker link and a bot's owner link
/// (ADR-0351).
fn every_link(world: &World) -> Vec<Policy> {
    let mut links = every_organization_link(world);
    links.push(rendered(
        world,
        Role::Worker,
        RoleScope::Organization,
        BOT,
        ACME,
    ));
    links.push(rendered(world, Role::Owner, RoleScope::Bot, LEE, BOT));
    links
}

/// The schema's symbolic entities, built once for every proof of a test.
fn symbolic(world: &World) -> CompiledSchema {
    CompiledSchema::new(world.engine.schema()).expect("the schema is complete")
}

fn composed(world: &World, policies: &[Policy]) -> PolicySet {
    world.compose(&[], policies).policy_set().clone()
}

fn every_request(schema: &Schema) -> Vec<RequestEnv> {
    let requests: Vec<RequestEnv> = schema.request_envs().collect();
    println!("analysis: {} request environments", requests.len());
    assert!(!requests.is_empty(), "the schema admits no request");
    requests
}

fn compiled(
    policies: &PolicySet,
    request: &RequestEnv,
    schema: &CompiledSchema,
) -> CompiledPolicySet {
    CompiledPolicySet::compile(policies, request, schema).expect("the policies compile")
}

/// A `forbid` that errors is skipped, so isolation is only as strong as
/// this (ADR-0137). Every policy of the tier and every link is proved
/// never to error, since the engine would answer such an error Deny.
#[tokio::test]
#[ignore = "needs cvc5: make -C policy suites"]
async fn no_system_policy_and_no_link_can_error_on_a_request_the_schema_admits() {
    let world = World::new();
    let schema = symbolic(&world);
    let policies = composed(&world, &every_link(&world));
    let mut proved = 0;
    let mut solver = compiler();
    for request in every_request(schema.schema()) {
        for policy in policies.policies() {
            let compiled =
                CompiledPolicy::compile(policy, &request, &schema).expect("the policy compiles");
            let never = solver.check_never_errors_opt(&compiled).await.unwrap();
            assert!(never, "{} errors on {request:?}", policy.id());
            proved += 1;
        }
    }
    println!("analysis: {proved} proofs");
}

/// ADR-0130 §5's global question: can anything outside an organization
/// reach a resource? The forbid is held against `permit` on everything,
/// which is wider than any set of links an organization can hold, so
/// the answer covers every organization's policies: members are the
/// only way in, and the proof reads them.
#[tokio::test]
#[ignore = "needs cvc5: make -C policy suites"]
async fn nothing_reaches_a_resource_but_a_member_of_its_organization() {
    let world = World::new();
    let schema = symbolic(&world);
    let mut links = every_link(&world);
    links.push(policy("everything", EVERYTHING));
    let widest = composed(&world, &links);
    let reach = set(&[MEMBERS_ONLY]);
    let mut solver = compiler();
    assert!(implied_everywhere(&mut solver, &schema, &widest, &reach).await);
}

/// The control: the same question of the form ADR-0137 rejected is
/// refuted, and what the solver found is a real Allow.
#[tokio::test]
#[ignore = "needs cvc5: make -C policy suites"]
async fn the_analysis_refutes_isolation_read_through_containment() {
    let world = World::new();
    let schema = symbolic(&world);
    let contained = set(&[EVERYTHING, CONTAINMENT]);
    let members = set(&[MEMBERS_ONLY]);
    let mut solver = compiler();
    let request = request_on(schema.schema(), "iam:bot.read", "Iam::User", "Iam::Bot");

    let counterexample = solver
        .check_implies_with_counterexample_opt(
            &compiled(&contained, &request, &schema),
            &compiled(&members, &request, &schema),
        )
        .await
        .unwrap()
        .expect("containment admits someone outside the members");

    let answer = Authorizer::new().is_authorized(
        &counterexample.request,
        &contained,
        &counterexample.entities,
    );
    assert_eq!(answer.decision(), Decision::Allow);
    let denied = Authorizer::new().is_authorized(
        &counterexample.request,
        world
            .compose(&[], &[policy("everything", EVERYTHING)])
            .policy_set(),
        &counterexample.entities,
    );
    assert_eq!(denied.decision(), Decision::Deny);
}

fn request_on(schema: &Schema, action: &str, principal: &str, resource: &str) -> RequestEnv {
    let action = cedar_action(action);
    schema
        .request_envs()
        .find(|request| {
            request.action().to_string() == action
                && request.principal().to_string() == principal
                && request.resource().to_string() == resource
        })
        .expect("the schema admits this request")
}

/// The Cedar form of a wire action: `iam:org.read` is
/// `Iam::Action::"org.read"`.
fn cedar_action(wire: &str) -> String {
    let (service, id) = wire.split_once(':').expect("a wire action holds a colon");
    let mut namespace = service.to_owned();
    namespace[..1].make_ascii_uppercase();
    format!("{namespace}::Action::\"{id}\"")
}

fn action_of(request: &RequestEnv) -> String {
    request.action().to_string()
}

/// With no link, the tier allows an installation's sending (ADR-0024),
/// an installation's hosting of bots on itself (ADR-0246) and a hosted
/// operator's ten delegable operations (ADR-0146), and nothing else, so
/// every other grant is a link someone can read. A bot's sending, its
/// work on its PC, its products and its Cowork are its worker link's
/// (ADR-0351), and nothing of them is the tier's alone.
#[tokio::test]
#[ignore = "needs cvc5: make -C policy suites"]
async fn the_tier_alone_allows_only_the_grants_its_adrs_name() {
    let world = World::new();
    let schema = symbolic(&world);
    let tier = composed(&world, &[]);
    let delegable: Vec<String> = DELEGABLE.iter().map(|wire| cedar_action(wire)).collect();
    let mut solver = compiler();
    let mut sending = 0;
    let mut hosting = 0;
    let mut delegated = Vec::new();
    let mut proved = 0;
    for request in every_request(schema.schema()) {
        let denied = solver
            .check_always_denies_opt(&compiled(&tier, &request, &schema))
            .await
            .unwrap();
        let operator = request.principal().to_string() == "Iam::Operator";
        if action_of(&request) == cedar_action("iam:message.send") {
            // From an installation to a bot, and no longer between two
            // bots, which is the worker link's (ADR-0351). Mail to a team
            // is a link's too (ADR-0394).
            let allowed = request.principal().to_string() == "Iam::Installation"
                && request.resource().to_string() == "Iam::Bot";
            assert_eq!(!denied, allowed, "the tier on {request:?}");
            sending += usize::from(allowed);
        } else if action_of(&request) == cedar_action("iam:bot.host") {
            // An installation on itself, whose app holds the operation
            // (`installation-bot-host`).
            let allowed = request.principal().to_string() == "Iam::Installation"
                && request.resource().to_string() == "Iam::Installation";
            assert_eq!(!denied, allowed, "the tier on {request:?}");
            hosting += usize::from(allowed);
        } else if operator && delegable.contains(&action_of(&request)) {
            assert!(!denied, "the tier stopped allowing {request:?}");
            delegated.push(action_of(&request));
        } else {
            assert!(denied, "the tier alone allows on {request:?}");
            proved += 1;
        }
    }
    assert_eq!(sending, 1);
    assert_eq!(hosting, 1);
    delegated.sort();
    delegated.dedup();
    let mut expected = delegable.clone();
    expected.sort();
    assert_eq!(delegated, expected);
    println!("analysis: {proved} proofs");
}

/// No `permit` of an organization widens an operator (ADR-0146): with
/// the widest `permit` composed, on every request an `Iam::Operator`
/// makes, what the set allows is what the tier alone allows. The
/// control: on the requests of other principals the same `permit` does
/// widen, so the proof is not an empty one.
#[tokio::test]
#[ignore = "needs cvc5: make -C policy suites"]
async fn no_organization_permit_widens_an_operator() {
    let world = World::new();
    let schema = symbolic(&world);
    let tier = composed(&world, &[]);
    let own = [policy("grn:acme/iam/policy/open", EVERYTHING)];
    // The set a decision composes for each kind of principal: the one
    // production composes, so the proof reads the code that guards.
    let for_operator = world.compose_as(OPERATOR, &[], &own).policy_set().clone();
    let for_user = world.compose_as(KIM, &[], &own).policy_set().clone();
    let mut solver = compiler();
    let (mut operators, mut widened) = (0, 0);
    for request in every_request(schema.schema()) {
        let is_operator = request.principal().to_string() == "Iam::Operator";
        let open = if is_operator {
            &for_operator
        } else {
            &for_user
        };
        let narrow = compiled(open, &request, &schema);
        let wide = compiled(&tier, &request, &schema);
        let held = solver.check_implies_opt(&narrow, &wide).await.unwrap();
        if is_operator {
            assert!(held, "an organization permit widens {request:?}");
            operators += 1;
        } else if !held {
            widened += 1;
        }
    }
    assert!(operators > 0, "the schema admits no operator request");
    assert!(
        widened > 0,
        "the open permit widened no request: no control"
    );
    println!("analysis: {operators} operator requests, {widened} widened");
}

/// `bot.watch` is carried by a grant or by nothing (ADR-0022), and
/// `bot.pc-host` is a bot owner's alone (ADR-0351): no link of an
/// organization's roles, nor a bot's worker link, reaches either, so an
/// administrator reads no member's bot's memory and runs none. The
/// control: the bot owner's link does reach both.
#[tokio::test]
#[ignore = "needs cvc5: make -C policy suites"]
async fn no_organization_role_holds_what_a_bots_owner_holds() {
    let world = World::new();
    let schema = symbolic(&world);
    let mut organization = every_organization_link(&world);
    organization.push(rendered(
        &world,
        Role::Worker,
        RoleScope::Organization,
        BOT,
        ACME,
    ));
    let linked = composed(&world, &organization);
    let owned = composed(
        &world,
        &[rendered(&world, Role::Owner, RoleScope::Bot, LEE, BOT)],
    );
    let owners: [String; 2] = [
        cedar_action("iam:bot.watch"),
        cedar_action("iam:bot.pc-host"),
    ];
    let mut solver = compiler();
    let requests: Vec<RequestEnv> = every_request(schema.schema())
        .into_iter()
        .filter(|request| owners.contains(&action_of(request)))
        .collect();
    assert_eq!(requests.len(), 6);
    let mut reached = 0;
    for request in requests {
        let denied = solver
            .check_always_denies_opt(&compiled(&linked, &request, &schema))
            .await
            .unwrap();
        assert!(denied, "an organization role reaches {request:?}");
        let by_owner = solver
            .check_always_denies_opt(&compiled(&owned, &request, &schema))
            .await
            .unwrap();
        reached += usize::from(!by_owner);
    }
    assert!(
        reached > 0,
        "the bot owner's link reached nothing: no control"
    );
}

/// One link, with nothing else.
fn one_link(world: &World, role: Role, scope: RoleScope, what: Named) -> PolicySet {
    let mut policies = PolicySet::new();
    policies
        .add(rendered(world, role, scope, ENG, what))
        .expect("the set is empty");
    policies
}

async fn implied_everywhere(
    solver: &mut Compiler,
    schema: &CompiledSchema,
    narrow: &PolicySet,
    wide: &PolicySet,
) -> bool {
    for request in every_request(schema.schema()) {
        let narrow = compiled(narrow, &request, schema);
        let wide = compiled(wide, &request, schema);
        if !solver.check_implies_opt(&narrow, &wide).await.unwrap() {
            return false;
        }
    }
    true
}

/// Each role holds all the one below it holds, which nothing in the
/// schema states: the action groups say it only action by action.
#[tokio::test]
#[ignore = "needs cvc5: make -C policy suites"]
async fn each_role_holds_what_the_role_below_it_holds() {
    let world = World::new();
    let schema = symbolic(&world);
    let mut solver = compiler();
    for (scope, resource) in [
        (RoleScope::Organization, ACME),
        (RoleScope::TeamOrProject, ENG),
    ] {
        for (below, above) in ROLE_PAIRS {
            let narrow = one_link(&world, below, scope, resource);
            let wide = one_link(&world, above, scope, resource);
            assert!(
                implied_everywhere(&mut solver, &schema, &narrow, &wide).await,
                "{above:?} does not hold what {below:?} holds"
            );
            // The control: the order matters, so the proof is not of
            // two sets that happen to be equal. The one pair that is
            // equal is the scoped owner and admin: all an owner adds
            // is `org.*`, which asks of an Org, and a scoped role
            // names a team or a project.
            let equal = scope == RoleScope::TeamOrProject && above == Role::Owner;
            assert_eq!(
                implied_everywhere(&mut solver, &schema, &wide, &narrow).await,
                equal,
                "{below:?} against {above:?} on {scope:?}"
            );
        }
    }
}

/// A team's or a project's role reaches what it names and nothing
/// inside it (ADR-0137), and so does a bot's owner role (ADR-0351),
/// where an organization's reaches what it contains.
#[tokio::test]
#[ignore = "needs cvc5: make -C policy suites"]
async fn a_scoped_role_reaches_only_what_it_names() {
    let world = World::new();
    let schema = symbolic(&world);
    let team: EntityUid = uid(ENG);
    let organization: EntityUid = uid(ACME);
    let only_team = set(&[&format!("permit (principal, action, resource == {team});")]);
    let only_organization = set(&[&format!(
        "permit (principal, action, resource == {organization});"
    )]);
    let mut solver = compiler();

    let scoped = one_link(&world, Role::Owner, RoleScope::TeamOrProject, ENG);
    assert!(implied_everywhere(&mut solver, &schema, &scoped, &only_team).await);

    // A bot's owner role reaches its bot and nothing else (ADR-0351).
    let bot: EntityUid = uid(BOT);
    let only_bot = set(&[&format!("permit (principal, action, resource == {bot});")]);
    let owned = one_link(&world, Role::Owner, RoleScope::Bot, BOT);
    assert!(implied_everywhere(&mut solver, &schema, &owned, &only_bot).await);

    let whole = one_link(&world, Role::Owner, RoleScope::Organization, ACME);
    assert!(!implied_everywhere(&mut solver, &schema, &whole, &only_organization).await);
}

/// What the proofs read is what a decision reads: a rendered link
/// answers as the link it stands for, on every question below.
#[test]
fn a_rendered_link_decides_as_the_link_does() {
    let world = World::new();
    let mut allowed = 0;
    for role in ROLES {
        for (scope, what) in [
            (RoleScope::Organization, ACME),
            (RoleScope::TeamOrProject, ENG),
        ] {
            check_rendered(&world, role, scope, ENG, what, &mut allowed);
        }
    }
    check_rendered(
        &world,
        Role::Worker,
        RoleScope::Organization,
        BOT,
        ACME,
        &mut allowed,
    );
    check_rendered(&world, Role::Owner, RoleScope::Bot, LEE, BOT, &mut allowed);
    assert!(allowed > 0, "no question reached a link");
}

/// Asks the questions below of one link and of its rendered text, and
/// counts what either allows.
fn check_rendered(
    world: &World,
    role: Role,
    scope: RoleScope,
    principal: Named,
    what: Named,
    allowed: &mut usize,
) {
    let linked = world.compose(&[link(role, scope, principal, what)], &[]);
    let static_form = world.compose(&[], &[rendered(world, role, scope, principal, what)]);
    for who in [KIM, LEE, OUTSIDER, BOT] {
        for action in [
            "iam:bot.read",
            "iam:bot.configure",
            "iam:bot.watch",
            "iam:bot.pc-host",
            "iam:document.read",
            "iam:message.send",
            "iam:org.delete",
            "iam:group.update",
        ] {
            for resource in [ACME, ENG, BOT] {
                let question = fixture::evaluation(who, action, resource);
                let Ok(request) = world.engine.request(&question) else {
                    continue;
                };
                let by_link = world.engine.decide(&request, &linked, &world.entities);
                let by_text = world.engine.decide(&request, &static_form, &world.entities);
                assert_eq!(
                    by_link.outcome, by_text.outcome,
                    "{who:?} {action} {resource:?}"
                );
                *allowed += usize::from(by_link.outcome == decision::Outcome::Allow);
            }
        }
    }
}
