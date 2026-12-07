/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1alpha1

// PolicyKinds groups rules by their ODRL policy kind.
// +kubebuilder:validation:XValidation:rule="!has(self.Set) || self.Set.all(rule, !has(rule.assigner))",message="Set rules must omit assigner"
// +kubebuilder:validation:XValidation:rule="!has(self.Offer) || self.Offer.all(rule, has(rule.assigner))",message="Offer rules require an assigner"
// +kubebuilder:validation:XValidation:rule="!has(self.Agreement) || self.Agreement.all(rule, has(rule.assigner))",message="Agreement rules require an assigner"
type PolicyKinds struct {
	// Set contains generic policy rules.
	Set []PolicyRule `json:"Set,omitempty"`

	// Offer contains rules proposed by the assigner.
	Offer []PolicyRule `json:"Offer,omitempty"`

	// Agreement contains rules agreed by both federation parties.
	Agreement []PolicyRule `json:"Agreement,omitempty"`
}

// PolicyRule describes a policy rule in ODRL 2.2 format.
type PolicyRule struct {
	// ID is the policy rule identifier.
	// +kubebuilder:validation:Required
	ID string `json:"id"`

	// Description explains the policy rule.
	Description string `json:"description"`

	// Assigner identifies the party making the offer or granting the rule.
	// In this two-party federation, the other party is inferred as the assignee.
	// Omit for Set; required for Offer and Agreement.
	// +kubebuilder:validation:Enum=guest;host
	Assigner string `json:"assigner,omitempty"`

	// Target identifies the federation party responsible for satisfying the rule's conditions.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Enum=guest;host
	Target string `json:"target"`

	// OnViolation specifies the action to take when a policy violation occurs:
	// abort (terminate the operation), warn (log a warning), suspend (pause the operation).
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Enum=abort;warn;suspend
	OnViolation string `json:"onViolation"`

	// Priority is the priority of the policy rule, with lower numbers indicating higher priority.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100
	// +kubebuilder:default=100
	Priority int32 `json:"priority"`

	// Constraint lists the logical conditions evaluated together.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinItems=1
	Constraint []PolicyConstraint `json:"constraint,omitempty"`
}

// PolicyConstraint describes one logical condition in a policy rule.
type PolicyConstraint struct {
	// +kubebuilder:validation:Required
	LeftOperand string `json:"leftOperand"`

	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Enum=eq;neq;isAnyOf;isNoneOf;lt;lteq;gt;gteq
	Operator string `json:"operator"`

	// +kubebuilder:validation:Required
	RightOperand string `json:"rightOperand"`

	// DataType optionally specifies the right operand's data type.
	// +kubebuilder:validation:Enum=string;boolean;integer;decimal;float;double;date;dateTime;time;duration;anyURI
	DataType string `json:"dataType,omitempty"`

	// Unit optionally specifies the right operand's unit of measure.
	Unit string `json:"unit,omitempty"`
}
