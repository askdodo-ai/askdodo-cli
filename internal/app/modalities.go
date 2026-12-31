package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/big"
	"time"

	"github.com/askdodo-ai/askdodo-cli/internal/catalog"
	"github.com/askdodo-ai/askdodo-cli/internal/chat"
	"github.com/askdodo-ai/askdodo-cli/internal/commands"
	"github.com/askdodo-ai/askdodo-cli/internal/config"
	"github.com/askdodo-ai/askdodo-cli/internal/image"
	"github.com/askdodo-ai/askdodo-cli/internal/speech"
)

type preparedModality struct {
	input      string
	payload    map[string]any
	imagePlan  *image.Plan
	chatPlan   *chat.Plan
	speechPlan *speech.Plan
	expires    time.Time
}

func (preparedModality) String() string   { return "preparedModality[private input redacted]" }
func (preparedModality) GoString() string { return "preparedModality[private input redacted]" }

func executeModality(ctx context.Context, inv commands.Invocation, stdout io.Writer) (int, error) {
	prepared, code, err := prepareModality(ctx, inv)
	if err != nil {
		return code, &commandError{code, err.Error(), "Check the exact model, live catalog conditions, and private input. No paid request was sent."}
	}
	if code == 4 && inv.Modality.Execute {
		prepared.payload["phase"] = "blocked"
		prepared.payload["complete"] = false
		prepared.payload["reason"] = "The public estimate exceeds the explicit budget. No credentials were read and no paid request was sent."
	}
	if !inv.Modality.Execute || code == 4 {
		return finishModality(inv, stdout, prepared.payload, code)
	}
	opts := inv.Modality
	if opts.Kind == "image" {
		input, err := readLocalInput(ctx, opts.PromptFile, opts.PromptStdin)
		if err != nil {
			return modalityStopped(inv, stdout, prepared, "not_submitted", err.Error(), 2)
		}
		prepared.input = input
		prepared.payload["input_read"] = true
		if err := image.ValidatePrompt(input, *prepared.imagePlan); err != nil {
			return modalityStopped(inv, stdout, prepared, "not_submitted", err.Error(), 2)
		}
	}
	var output *speech.Output
	if opts.Kind == "speech" {
		output, err = speech.PrepareOutput(opts.Output)
		if err != nil {
			return modalityStopped(inv, stdout, prepared, "not_submitted", err.Error(), 2)
		}
		defer output.Close()
	}
	if !opts.AcceptPriceChange {
		approved, err := confirmPaidSummary(ctx, modalityPaymentSummary(prepared.payload), prepared.expires)
		if err != nil {
			code := 2
			if errors.Is(err, errQuoteExpired) {
				code = 3
			}
			if errors.Is(err, errPrivateInputCanceled) {
				code = 5
			}
			return modalityStopped(inv, stdout, prepared, "not_submitted", err.Error(), code)
		}
		if !approved {
			return modalityStopped(inv, stdout, prepared, "confirmation_declined", "Payment was not confirmed with PAY on a real terminal; no paid request was sent.", 4)
		}
	}
	if ctx.Err() != nil {
		return modalityStopped(inv, stdout, prepared, "canceled", "Execution was canceled before submission; no paid request was sent.", 5)
	}
	if time.Now().After(prepared.expires) {
		return modalityStopped(inv, stdout, prepared, "estimate_expired", "The public estimate expired. Refresh it before a paid request; nothing was submitted.", 3)
	}
	credential, err := config.LoadCredential(inv.APIKeyFile)
	if err != nil {
		return modalityStopped(inv, stdout, prepared, "not_submitted", err.Error(), 2)
	}
	prepared.payload["credential_accessed"] = true
	prepared.payload["credential_source"] = credential.Source
	if ctx.Err() != nil || time.Now().After(prepared.expires) {
		return modalityStopped(inv, stdout, prepared, "not_submitted", "Execution was canceled or the estimate expired while selecting credentials. No paid request was sent.", 3)
	}
	switch opts.Kind {
	case "chat":
		return executePreparedChat(ctx, inv, prepared, credential.Secret(), stdout)
	case "image":
		return executePreparedImage(ctx, inv, prepared, credential.Secret(), stdout)
	case "speech":
		return executePreparedSpeech(ctx, inv, prepared, credential.Secret(), output, stdout)
	}
	return 2, &commandError{2, "Unsupported operation.", "Run askdodo --help."}
}

func prepareModality(ctx context.Context, inv commands.Invocation) (preparedModality, int, error) {
	opts := inv.Modality
	prepared := preparedModality{}
	if opts.Kind != "image" && (opts.PromptFile != "" || opts.PromptStdin) {
		input, err := readLocalInput(ctx, opts.PromptFile, opts.PromptStdin)
		if err != nil {
			return prepared, 2, err
		}
		prepared.input = input
	}
	catalogType := map[string]string{"chat": "text", "image": "image", "speech": "audio"}[opts.Kind]
	rows, metadata, err := catalog.Load(ctx, catalogType, "", "", "")
	if err != nil {
		return prepared, 5, fmt.Errorf("The live public catalog could not be read. No credentials or private input were uploaded.")
	}
	return prepareModalityData(inv, prepared.input, rows, metadata)
}

func prepareModalityData(inv commands.Invocation, input string, rows []map[string]any, metadata map[string]any) (preparedModality, int, error) {
	opts := inv.Modality
	prepared := preparedModality{input: input}
	conditions := map[string]any{"model": opts.Model, "count": 1}
	var unit, total, credits string
	switch opts.Kind {
	case "chat":
		plan, err := chat.Prepare(rows, chat.Options{Model: opts.Model, MaxTokens: opts.MaxTokens, InputTokens: opts.InputTokens, RequireZDR: opts.RequireZDR, RequireTEE: opts.RequireTEE}, prepared.input)
		if err != nil {
			return prepared, modalityErrorCode(err), err
		}
		prepared.chatPlan = &plan
		unit, total, credits = plan.UnitUSD, plan.TotalUSD, plan.Credits
		conditions["input_tokens"] = plan.InputTokens
		conditions["max_tokens"] = plan.MaxTokens
		conditions["input_token_method"] = plan.InputTokenMethod
		conditions["input_token_scope"] = "Local user text and fixed message allowance only; additional gateway/model input can make actual usage and charges higher."
		conditions["protocol"] = "chat_completions"
		conditions["stream"] = false
		conditions["tools"] = "none"
		conditions["zero_data_retention"] = plan.ZeroDataRetention
		conditions["tee"] = plan.TEE
	case "image":
		plan, err := image.Estimate(rows, image.Options{Model: opts.Model, Resolution: opts.Resolution})
		if err != nil {
			return prepared, modalityErrorCode(err), err
		}
		prepared.imagePlan = &plan
		unit, total, credits = plan.UnitUSD, plan.TotalUSD, plan.Credits
		conditions["resolution"] = plan.Resolution
		conditions["references"] = "none"
	case "speech":
		plan, err := speech.Estimate(rows, speech.Options{Model: opts.Model, Voice: opts.Voice, Format: opts.Format}, prepared.input)
		if err != nil {
			return prepared, modalityErrorCode(err), err
		}
		prepared.speechPlan = &plan
		unit, total, credits = plan.UnitUSD, plan.UnitUSD, plan.Credits
		conditions["voice"] = plan.Voice
		conditions["format"] = plan.Format
		conditions["code_points"] = plan.CodePoints
		conditions["billed_characters"] = plan.BilledCharacters
	default:
		return prepared, 2, fmt.Errorf("Unsupported operation.")
	}
	payload, code, err := modalityPayload(inv, conditions, unit, total, credits)
	if err != nil {
		return prepared, 5, err
	}
	for key, value := range metadata {
		payload[key] = value
	}
	payload["estimate_source"] = metadata["source"]
	payload["estimate_fetched_at"] = metadata["fetched_at"]
	payload["input_read"] = prepared.input != ""
	fetched, ok := metadata["fetched_at"].(string)
	if !ok {
		return prepared, 5, fmt.Errorf("The public catalog timestamp is invalid.")
	}
	timestamp, err := time.Parse(time.RFC3339, fetched)
	if err != nil {
		return prepared, 5, fmt.Errorf("The public catalog timestamp is invalid.")
	}
	prepared.expires = timestamp.Add(60 * time.Second)
	prepared.payload = payload
	return prepared, code, nil
}

func modalityPayload(inv commands.Invocation, conditions map[string]any, unit, total, credits string) (map[string]any, int, error) {
	opts := inv.Modality
	amount, ok := new(big.Rat).SetString(total)
	if !ok || amount.Sign() < 0 {
		return nil, 5, fmt.Errorf("The catalog estimate is not a valid nonnegative amount.")
	}
	row := map[string]any{"id": opts.Model, "status": "estimated", "unit_usd": unit, "total_usd": total, "credits": credits, "within_budget": nil}
	conditions["budget_usd"] = nil
	code := 0
	if opts.BudgetUSD != "" {
		budget, ok := new(big.Rat).SetString(opts.BudgetUSD)
		if !ok {
			return nil, 2, fmt.Errorf("Invalid budget.")
		}
		conditions["budget_usd"] = decimalUSD(budget)
		row["within_budget"] = amount.Cmp(budget) <= 0
		row["budget_remaining_usd"] = decimalUSD(new(big.Rat).Sub(budget, amount))
		if amount.Cmp(budget) > 0 {
			code = 4
		}
	}
	kind := map[string]string{"chat": "chat", "image": "image_generation", "speech": "audio_speech"}[opts.Kind]
	return map[string]any{
		"schema_version": 1, "kind": kind, "phase": "preview", "complete": true, "submitted": false,
		"request_attempted": false, "input_uploaded": false, "credential_accessed": false,
		"price_locked": false, "strict_spending_cap": false, "accepted_price_change": opts.AcceptPriceChange,
		"conditions": conditions, "results": []map[string]any{row},
		"note": "Local input and live public-catalog estimate only. No API key was read and no private input was uploaded. This estimate is not a locked price or a hard spending cap; paid execution requires explicit consent.",
	}, code, nil
}

func modalityPaymentSummary(payload map[string]any) string {
	conditions, _ := payload["conditions"].(map[string]any)
	results, _ := payload["results"].([]map[string]any)
	if len(results) != 1 {
		return "The paid action could not be summarized safely."
	}
	summary := fmt.Sprintf("PAID %v REQUEST\nModel: %v\nCount: 1\nEstimated unit USD: %v\nEstimated total USD: %v\nBudget USD: %v", payload["kind"], conditions["model"], results[0]["unit_usd"], results[0]["total_usd"], conditions["budget_usd"])
	for _, key := range []string{"resolution", "voice", "format", "input_tokens", "max_tokens"} {
		if value, ok := conditions[key]; ok {
			summary += fmt.Sprintf("\n%s: %v", key, value)
		}
	}
	if payload["kind"] == "chat" {
		summary += "\nInput-token estimate covers local user text only. Gateway/model-added input is not included; actual input usage and charges can be higher."
	}
	return summary
}

func modalityStopped(inv commands.Invocation, stdout io.Writer, prepared preparedModality, phase, reason string, code int) (int, error) {
	prepared.payload["phase"] = phase
	prepared.payload["reason"] = reason
	prepared.payload["complete"] = false
	prepared.payload["note"] = "No paid request was sent. Refresh the public estimate and review the selected conditions before any future execution."
	return finishModality(inv, stdout, prepared.payload, code)
}

func finishModality(inv commands.Invocation, stdout io.Writer, payload map[string]any, code int) (int, error) {
	if err := writeResult(stdout, payload, inv.JSON); err != nil {
		return 5, &commandError{5, "Cannot write operation output.", "Inspect any saved job identity and account Usage; do not repeat a paid operation automatically."}
	}
	return code, nil
}

func modalityErrorCode(err error) int {
	var text *chat.Error
	if errors.As(err, &text) {
		switch text.Kind {
		case "invalid_request":
			return 2
		case "catalog_unknown":
			return 3
		case "policy":
			return 4
		}
		return 5
	}
	var picture *image.Error
	if errors.As(err, &picture) {
		switch picture.Kind {
		case "invalid_request":
			return 2
		case "quote_required", "catalog_unknown":
			return 3
		}
		return 5
	}
	var voice *speech.Error
	if errors.As(err, &voice) {
		switch voice.Kind {
		case "invalid_request", "output":
			return 2
		case "catalog_unknown":
			return 3
		}
		return 5
	}
	return 5
}
