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

`spec.negotiation` is optional and contains the Guest's parameters and offer.
The controller's maximum round count is a constant (currently 5); each individual
offer counts as one round. The initial Guest and Host offers occupy rounds 1 and 2.
The Host configures its parameters in `status.negotiation.parameters` on the
Host copy through the status subresource. Rules reuse the `PolicyRule` type: each
expression uses an `offer` map, for example `offer.cpu > 0`, and must compile to
a boolean. `priorityOrder` lists field names from highest to lowest priority.
Fields omitted from a partner's response are treated as accepted without explicit
acknowledgement.

The controller checks expression syntax and result type, logs validation errors,
sets the agreement state to `FAILED`, and stops reconciliation. This check
is not admission validation: Kubernetes can store an invalid
expression. The negotiation state machine and runtime evaluation are not implemented
by this configuration alone. The Kubernetes transport copies the initial Guest
configuration to the Host; subsequent offer synchronization is not yet implemented.

The Guest manager needs status access to mirror Host status to its local copy.
