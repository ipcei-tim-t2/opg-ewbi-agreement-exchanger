# Agreement Exchanger Architecture

The Agreement Exchanger manages Katalis's pre-federation phase.
It supports partner discovery and optional negotiation of policy rules between the Guest and the Host.

## Purpose

The component aims to:

- Enable the Guest to discover the Host's regions and capabilities.
- Establish the policy context for a federation.
- Allow the Guest and Host to negotiate policy rules, or skip negotiation if the Host accepts bypass.

## Pre-Agreement Flow

```mermaid
sequenceDiagram
    participant Guest
    participant Host
    Guest->>Host: Request partner discovery (PartnerDiscovery)
    Host-->>Guest: Discovery status (regions, rules, context)
    opt Policy negotiation
    Note over Guest,Host: Negotiation may be skipped if the Host accepts bypass.
        Guest->>Host: Negotiate policy rules
        Host-->>Guest: Negotiation result
    end
    Note over Guest,Host: If a valid contract is active between the parties,<br/>they can proceed to the Federation Manager.
```

## Components

The API group is `policy.opg.ewbi.katalis.com/v1alpha1`. It defines two namespaced custom resources (CRs), reconciled by the Agreement Exchanger controllers:

- `PartnerDiscovery` exchanges partner capabilities and maintains the discovery context.
- `FederationAgreement` associates a policy version with a discovery context and tracks agreement progress.

### PartnerDiscovery

The Guest creates a discovery request. The Host-side resource returns the available policy version, context identifiers, regions, and rules; the Guest controller synchronizes this status back to its resource.

#### Regions and rules

Regions describe general partner capabilities. Each region has an identifier and may include features such as HCP/GPU availability, energy use, or SLA tier.

Rules express policy conditions as **CEL expressions**. Each rule identifies the responsible party and the action to take if the condition is violated.

#### Policy ID and negotiation bypass

`policyId` is the code of a policy previously agreed upon by the two partners through other channels. The Host can accept the bypass if it recognizes the policy, allowing negotiation to be skipped. An empty `policyId` initializes bypass as denied; a supplied value initializes it as pending.

#### Context IDs and renewal

The context identifiers distinguish the stages of pre-federation: 
- `preAgreementContextId` identifies the context used for policy negotiation;
- `agreementContextId` identifies the agreement context needed to proceed to the Federation Manager. 

When bypass is accepted, the Host derives the agreement context directly from the pre-agreement context. Contexts expire after seven days, with renewal scheduled one hour before expiry. If the Host locks an expired context, the Guest can request its renewal.

See the [PartnerDiscovery sample](../config/samples/policy_v1alpha1_partnerdiscovery.yaml).

### FederationAgreement

The agreement flow is still under development. The Guest must provide the policy version code (`latestVersionId`) and the associated `preAgreementContextId` from discovery. The current implementation does not allow two parallel negotiations with the same Host using the same pre-agreement context.

See the [FederationAgreement sample](../config/samples/policy_v1alpha1_federationagreement.yaml).

#### Negotiation configuration

`spec.negotiation` contains the Guest's rules and defaults to `{}` when omitted.
The Host configures its rules in `status.negotiation.rules` on the
Host copy through the status subresource. Rules are optional and reuse the `PolicyRule` type.

Expressions support comparisons between a field path and a literal, combined
with `&&`. Numeric fields support `==`, `!=`, `<`, `<=`, `>` and `>=`; strings
and booleans support equality and inequality. Nested fields use dot notation.
Presence checks (`has(field)` and `!has(field)`) and membership checks
(`literal in field` and `!(literal in field)`) are also supported. `||`,
arbitrary functions, methods, comprehensions, and the `oldObject` variable
(including its fields) are rejected. Values are not interpreted as Kubernetes
quantities.

When the Host has supplied at least one rule, the Host intersects its rules
with the Guest's and stores the most restrictive expressions in
`status.negotiation.proposedOffer`. The expressions in the list are combined
with logical AND; no individual value is chosen. A constraint specified by
only one partner is retained. A contradiction between the partners' rules
sets the negotiation state to `CONFLICT`; contradictory rules within one
partner's own ruleset set it to `ERROR`. Without Host rules, the negotiation
is `PENDING` and no proposal is produced. Removing Host rules returns it to
`PENDING`.

When the Host has rules, both partners' expressions are checked for syntax,
types and the supported subset as part of proposal construction. Identifiers
are dynamically typed, so type checking is partial; expressions are not
evaluated at runtime.

#### Negotiation implementation flow

The [`negotiation`](../internal/negotiation) package builds a proposal in the
following steps:

```text
builder → parser → atom
        → resolver → atom
                   → numbers

parser → numbers
```

1. [`builder.go`](../internal/negotiation/builder.go) passes the Guest and Host
   expressions separately to `parseConstraints`.
2. [`parser.go`](../internal/negotiation/parser.go) parses and type-checks CEL,
   then extracts supported constraints as `Atom` values defined in
   [`atom.go`](../internal/negotiation/atom.go). It uses
   [`numbers.go`](../internal/negotiation/numbers.go) to recognize supported
   numeric literals.
3. The builder calls `intersectConstraintSet` in
   [`resolver.go`](../internal/negotiation/resolver.go) to check and simplify
   each partner's constraints, then intersects the two sets. The resolver also
   uses `numbers.go` to compare numeric values as exact rationals.
4. The builder returns the remaining expressions as a proposed offer, or
   reports a conflict or error without an offer.

The proposal is not an approved agreement. Final approval is deferred.
Invalid expressions cause an error during Host negotiation and set the
agreement state to `FAILED`. Expressions are not checked on the Guest or before
Host rules exist; this is not admission validation, so Kubernetes can store an
invalid expression. The Kubernetes transport copies the initial Guest
configuration to the Host; subsequent rule synchronization is not yet implemented.

The Guest manager needs status access to mirror Host status to its local copy.
