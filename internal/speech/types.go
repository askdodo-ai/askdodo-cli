// Package speech estimates and performs explicitly authorized synchronous TTS.
package speech

import (
	"crypto/sha256"
	"net/http"
)

const Endpoint = "https://gateway.askdodo.com/api/v1/audio/speech"

// Options select one declared TTS row. Empty voice/format use its declared defaults.
type Options struct{ Model, Voice, Format string }

// Plan contains safe estimate metadata only. Text remains in caller memory.
type Plan struct {
	Model, Voice, Format, UnitUSD, Credits string
	CodePoints, BilledCharacters           int64
	digest                                 [sha256.Size]byte
	verified                               bool
	approved                               approvedPlan
}

type approvedPlan struct {
	options          Options
	unitUSD, credits string
	points, billed   int64
}

func (plan Plan) unchanged() bool {
	return plan.verified && plan.Model == plan.approved.options.Model && plan.Voice == plan.approved.options.Voice && plan.Format == plan.approved.options.Format && plan.UnitUSD == plan.approved.unitUSD && plan.Credits == plan.approved.credits && plan.CodePoints == plan.approved.points && plan.BilledCharacters == plan.approved.billed
}

type Response struct {
	Path             string
	BillingRequestID string
	Bytes            int64
	FetchedAt        string
}

// Error never includes private text, keys, URLs, or upstream response bodies.
type Error struct {
	Kind, Code          string
	BillingRequestID    string
	HTTPStatus          int
	SubmissionUncertain bool
}

func (e *Error) Error() string {
	message := "Speech output could not be confirmed."
	switch e.Kind {
	case "invalid_request":
		message = "The speech text, model, voice, or format is not supported."
	case "catalog_unknown":
		message = "The public catalog does not establish one complete speech estimate."
	case "output":
		message = "The speech destination could not be prepared or saved without overwriting a file."
	case "authentication":
		message = "The speech service rejected the selected credentials."
	case "permission":
		message = "The speech service denied this account access."
	case "rate_limit":
		message = "The speech service is rate limited."
	}
	if e.SubmissionUncertain {
		message += " Billing may have occurred; check Usage before another paid attempt. The command did not retry."
	}
	return message
}

func invalid(code string) *Error { return &Error{Kind: "invalid_request", Code: code} }
func unknown(code string) *Error { return &Error{Kind: "catalog_unknown", Code: code} }
func outputError() *Error        { return &Error{Kind: "output", Code: "destination_unavailable"} }
func uncertain(code string) *Error {
	return &Error{Kind: "upstream", Code: code, SubmissionUncertain: true}
}

// Client has a fixed production endpoint. Transport permits local, credential-free
// inspection without exposing a configurable network origin in the CLI.
type Client struct{ Transport http.RoundTripper }

func NewClient() *Client { return &Client{} }
