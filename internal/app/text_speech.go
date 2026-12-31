package app

import (
	"context"
	"encoding/json"
	"io"
	"math/big"

	"github.com/askdodo-ai/askdodo-cli/internal/chat"
	"github.com/askdodo-ai/askdodo-cli/internal/commands"
	"github.com/askdodo-ai/askdodo-cli/internal/speech"
)

func markModalityAttempt(payload map[string]any, endpoint string) {
	payload["source"] = endpoint
	payload["fetched_at"] = nil
	payload["request_attempted"] = true
	payload["submitted"] = nil
	payload["input_uploaded"] = nil
	payload["phase"] = "submission_unknown"
	attachBillingReference(payload, "")
	payload["complete"] = false
	payload["note"] = "One paid request was attempted once. An estimate is not a final charge; inspect account Usage before any new attempt. The command never retries paid requests automatically."
}

func executePreparedChat(ctx context.Context, inv commands.Invocation, prepared preparedModality, key string, stdout io.Writer) (int, error) {
	payload := prepared.payload
	markModalityAttempt(payload, chat.Endpoint)
	response, err := chat.NewClient().Execute(ctx, key, prepared.input, *prepared.chatPlan)
	if err != nil {
		if value, ok := err.(*chat.Error); ok {
			attachBillingReference(payload, value.BillingRequestID)
			payload["error"] = map[string]any{"kind": value.Kind, "code": value.Code, "http_status": value.HTTPStatus, "submission_uncertain": value.SubmissionUncertain}
			if !value.SubmissionUncertain {
				payload["submitted"] = false
			}
		}
		payload["reason"] = "The chat outcome could not be confirmed. No automatic replay was made; inspect account Usage."
		return finishModality(inv, stdout, payload, 5)
	}
	attachBillingReference(payload, response.BillingRequestID)
	payload["submitted"] = true
	payload["input_uploaded"] = true
	payload["phase"] = "completed"
	payload["fetched_at"] = response.FetchedAt
	payload["complete"] = response.Complete && response.UsageKnown
	payload["response"] = map[string]any{"id": response.ID, "provider_id": response.ID, "id_source": "provider_response", "model": response.Model, "text": response.Text, "refusal": response.Refusal, "finish_reason": response.FinishReason, "usage_known": response.UsageKnown}
	if response.UsageKnown {
		payload["response"].(map[string]any)["usage"] = map[string]any{"input_tokens": response.Usage.InputTokens, "output_tokens": response.Usage.OutputTokens, "total_tokens": response.Usage.TotalTokens}
		estimated, estimatedOK := new(big.Int).SetString(string(prepared.chatPlan.InputTokens), 10)
		reported, reportedOK := new(big.Int).SetString(string(response.Usage.InputTokens), 10)
		if estimatedOK && reportedOK {
			difference := new(big.Int).Sub(reported, estimated)
			comparison := map[string]any{"estimated_local_user_input_tokens": prepared.chatPlan.InputTokens, "reported_input_tokens": response.Usage.InputTokens, "reported_minus_estimated_tokens": json.Number(difference.String()), "reported_exceeds_estimate": difference.Sign() > 0}
			if difference.Sign() > 0 {
				comparison["warning"] = "Reported input exceeds the local user-input estimate. Gateway/model-added input may contribute; token usage is not a billing receipt."
			}
			payload["response"].(map[string]any)["input_usage_comparison"] = comparison
		}
	}
	payload["note"] = "One non-streaming text request was sent. Response usage is actual reported token usage; the public estimate is not the final account charge. No tool continuation or automatic retry was performed."
	code := 0
	if !response.Complete || !response.UsageKnown {
		code = 3
		payload["phase"] = "incomplete"
		payload["reason"] = "The result was truncated, refused, handed off, empty, or missing usage. Do not treat it as a complete answer or automatically replay it."
	}
	return finishModality(inv, stdout, payload, code)
}

func executePreparedSpeech(ctx context.Context, inv commands.Invocation, prepared preparedModality, key string, output *speech.Output, stdout io.Writer) (int, error) {
	payload := prepared.payload
	markModalityAttempt(payload, speech.Endpoint)
	response, err := speech.NewClient().Speak(ctx, key, *prepared.speechPlan, prepared.input, output)
	if err != nil {
		if value, ok := err.(*speech.Error); ok {
			attachBillingReference(payload, value.BillingRequestID)
			payload["error"] = map[string]any{"kind": value.Kind, "code": value.Code, "http_status": value.HTTPStatus, "submission_uncertain": value.SubmissionUncertain}
			if !value.SubmissionUncertain {
				payload["submitted"] = false
			}
		}
		payload["reason"] = "Speech output could not be confirmed. Billing may have occurred; inspect Usage before a new request. No automatic retry was made."
		return finishModality(inv, stdout, payload, 5)
	}
	attachBillingReference(payload, response.BillingRequestID)
	payload["submitted"] = true
	payload["input_uploaded"] = true
	payload["complete"] = true
	payload["phase"] = "completed"
	payload["fetched_at"] = response.FetchedAt
	payload["output"] = map[string]any{"path": response.Path, "bytes": response.Bytes}
	payload["note"] = "One paid speech request completed and its validated media was saved to a new file. The public character estimate is not an account billing receipt."
	return finishModality(inv, stdout, payload, 0)
}
