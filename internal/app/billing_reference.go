package app

import "github.com/askdodo-ai/askdodo-cli/internal/billing"

// A confirmed server UUID is a lookup reference, never evidence of a charge or
// settlement. Inference and anonymous catalog paths do not call billing APIs.
func attachBillingReference(payload map[string]any, identifier string) {
	payload["billing_request_id"] = nil
	payload["billing_show_command"] = nil
	payload["billing_checked"] = false
	normalized, err := billing.NormalizeRequestID(identifier)
	if err != nil {
		payload["billing_reference_note"] = "No confirmed gateway billing reference is available. Provider IDs, local IDs, and an error alone are not proof of a charge."
		return
	}
	payload["billing_request_id"] = normalized
	payload["billing_show_command"] = "askdodo usage show " + normalized
	payload["billing_reference_note"] = "Confirmed server request reference only. Billing has not been queried; this identifier is not proof of a charge or settlement."
}
