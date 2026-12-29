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

Each expression must be a single comparison between a field and a literal constant,
for example `cpu >= 500`. Use separate rules for additional comparisons.
Numeric comparisons support `==`, `<`, `<=`, `>` and `>=`; strings, booleans and
literal arrays support equality only. Nested fields use dot notation. Numeric
values follow CEL's finite-precision integer and floating-point semantics.

When the Host has supplied at least one rule, it intersects both partners' rules
per field and stores the most restrictive expressions in the list
`status.negotiation.proposedOffer`. The expressions in the list are combined
with logical AND; no individual value is chosen. Open or unbounded intervals
are allowed. An empty interval or incompatible equalities set the negotiation
state to `Conflict` with a reason for human resolution. A constraint specified
by only one partner is retained. Without Host rules, no proposal is produced.

Expressions are checked for syntax and the supported comparison subset before
negotiation, but are not type-checked or evaluated at runtime.

The proposal is not an approved agreement. Final approval is deferred.
The controller checks expression syntax and the supported subset before proceeding. It logs errors,
sets the agreement state to `FAILED`, and stops reconciliation. This check
is not admission validation: Kubernetes can store an invalid
expression. The Kubernetes transport copies the initial Guest
configuration to the Host; subsequent rule synchronization is not yet implemented.

The Guest manager needs status access to mirror Host status to its local copy.
