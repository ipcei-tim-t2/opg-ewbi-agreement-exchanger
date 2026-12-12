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

type PolicyOnViolation string

const (
	// policy on violation values.
	PolicyOnViolationAbort   PolicyOnViolation = "ABORT"
	PolicyOnViolationWarn    PolicyOnViolation = "WARN"
	PolicyOnViolationSuspend PolicyOnViolation = "SUSPEND"
	PolicyOnViolationQuota   PolicyOnViolation = "QUOTA"
)

// PolicyRule describes a policy rule whose condition is expressed in CEL.
type PolicyRule struct {
	// ID is the policy rule identifier.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9]+$`
	ID string `json:"id"`

	// Description explains the policy rule.
	Description string `json:"description,omitempty"`

	// Target identifies the federation party responsible for satisfying the rule's conditions.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Enum=HOST;GUEST
	Target PartnerDiscoveryRelation `json:"target"`

	// OnViolation specifies the action to take when a policy violation occurs:
	// ABORT (terminate the operation), WARN (log a warning), SUSPEND (pause the operation), QUOTA (limit on a quota).
	// +kubebuilder:default:="SUSPEND"
	// +kubebuilder:validation:Enum=ABORT;WARN;SUSPEND;QUOTA
	OnViolation PolicyOnViolation `json:"onViolation,omitempty"`

	// Expression is the CEL boolean expression that describes this rule's condition.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Expression string `json:"expression"`
}
