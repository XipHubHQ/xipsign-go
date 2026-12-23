package xipsign

// The check that a webhook came from XipSign: Standard Webhooks' v1 signature, the base64
// HMAC-SHA256, under your signing secret, of the request's webhook-id, a dot, its
// webhook-timestamp, a dot and its body as it came. Each signature is compared by hmac.Equal, in
// constant time. testdata/webhooks.json holds the cases it is held to, which another language's
// check can read as they are.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// webhookSecretPrefix is what a signing secret starts with, before the base64 of its key.
	webhookSecretPrefix = "whsec_"
	// webhookSignatureVersion is the version of the scheme each signature this check takes starts
	// with.
	webhookSignatureVersion = "v1"
)

// WebhookVerificationReason says why VerifyWebhook refused a request.
type WebhookVerificationReason string

const (
	// WebhookSecretInvalid: no secret was given, or one isn't whsec_ and the base64 of a key.
	WebhookSecretInvalid WebhookVerificationReason = "secret_invalid"
	// WebhookToleranceInvalid: the tolerance given is less than 0.
	WebhookToleranceInvalid WebhookVerificationReason = "tolerance_invalid"
	// WebhookHeadersMissing: the request has no webhook-id, webhook-timestamp or webhook-signature.
	WebhookHeadersMissing WebhookVerificationReason = "headers_missing"
	// WebhookTimestampInvalid: webhook-timestamp isn't a count of whole seconds.
	WebhookTimestampInvalid WebhookVerificationReason = "timestamp_invalid"
	// WebhookTimestampOutsideTolerance: webhook-timestamp is further from now than the tolerance.
	WebhookTimestampOutsideTolerance WebhookVerificationReason = "timestamp_outside_tolerance"
	// WebhookBodyInvalid: the body, signed, isn't an event.
	WebhookBodyInvalid WebhookVerificationReason = "body_invalid"
	// WebhookSignatureMismatch: no v1 signature in webhook-signature is the request's under any
	// secret given.
	WebhookSignatureMismatch WebhookVerificationReason = "signature_mismatch"
)

// WebhookVerificationError is what VerifyWebhook answers where it refuses a request: one message,
// with Reason saying why.
type WebhookVerificationError struct {
	// Reason is why the request wasn't taken.
	Reason WebhookVerificationReason
}

// Error answers the one message, whatever the reason.
func (e *WebhookVerificationError) Error() string { return messageWebhookUnverified }

// RecipientID answers the recipient whose turn an event tells of, the recipient_id its data
// carries: recipient.signed, recipient.approved and recipient.handed_off each carry one. An event of
// an envelope carries none, and answers "".
func (o *WebhookEvent) RecipientID() string {
	if o == nil {
		return ""
	}
	recipient, _ := o.Data.AdditionalProperties["recipient_id"].(string)
	return recipient
}

// VerifyWebhook answers the event a webhook carries, once its signature is XipSign's under one of
// your secrets and its webhook-timestamp is no further from now than WebhookTolerance. Otherwise it
// answers a *WebhookVerificationError. body is the request's body as it came: a body parsed as JSON
// and written again isn't the one XipSign signed. header is the request's, its names in any case.
// secrets are the webhook's signing secret, whsec_..., or each of them while you hold two. Take
// each event once: XipSign sends one that isn't taken again, with the same webhook-id.
func VerifyWebhook(body []byte, header http.Header, secrets ...string) (*WebhookEvent, error) {
	return verifyWebhookAt(time.Now(), body, header, WebhookTolerance, secrets)
}

// VerifyWebhookWithTolerance is VerifyWebhook with how far the request's webhook-timestamp may be
// from now, either way, 0 or more, in place of WebhookTolerance. It counts whole seconds.
func VerifyWebhookWithTolerance(body []byte, header http.Header, tolerance time.Duration, secrets ...string) (*WebhookEvent, error) {
	return verifyWebhookAt(time.Now(), body, header, tolerance, secrets)
}

// timestampForm is a webhook-timestamp's: whole seconds, in digits alone.
var timestampForm = regexp.MustCompile(`^[0-9]+$`)

// verifyWebhookAt is the check, at the instant now: the secrets, the tolerance, the headers, the
// timestamp and how far it is from now, the signature, then the event, in that order, each refusal
// its reason.
func verifyWebhookAt(now time.Time, body []byte, header http.Header, tolerance time.Duration, secrets []string) (*WebhookEvent, error) {
	keys, ok := keysOf(secrets)
	if !ok {
		return nil, &WebhookVerificationError{Reason: WebhookSecretInvalid}
	}
	if tolerance < 0 {
		return nil, &WebhookVerificationError{Reason: WebhookToleranceInvalid}
	}
	id := headerOf(header, "webhook-id")
	timestamp := headerOf(header, "webhook-timestamp")
	signatures := headerOf(header, "webhook-signature")
	if id == "" || timestamp == "" || signatures == "" {
		return nil, &WebhookVerificationError{Reason: WebhookHeadersMissing}
	}
	if !timestampForm.MatchString(timestamp) {
		return nil, &WebhookVerificationError{Reason: WebhookTimestampInvalid}
	}
	// A count of seconds past int64 is digits too, and as far from now as a count can be.
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	distance := now.Unix() - seconds
	if distance < 0 {
		distance = -distance
	}
	if err != nil || distance > int64(tolerance/time.Second) {
		return nil, &WebhookVerificationError{Reason: WebhookTimestampOutsideTolerance}
	}
	signed := make([]byte, 0, len(id)+len(timestamp)+2+len(body))
	signed = append(signed, id+"."+timestamp+"."...)
	signed = append(signed, body...)
	if !signedByAny(keys, signatures, signed) {
		return nil, &WebhookVerificationError{Reason: WebhookSignatureMismatch}
	}
	var event WebhookEvent
	if err := json.Unmarshal(body, &event); err != nil {
		return nil, &WebhookVerificationError{Reason: WebhookBodyInvalid}
	}
	return &event, nil
}

// keysOf answers the HMAC key of each secret given, and false where none is given or one isn't
// whsec_ and the base64 of a key.
func keysOf(secrets []string) ([][]byte, bool) {
	if len(secrets) == 0 {
		return nil, false
	}
	keys := make([][]byte, 0, len(secrets))
	for _, secret := range secrets {
		encoded, prefixed := strings.CutPrefix(secret, webhookSecretPrefix)
		key, ok := base64Bytes(encoded)
		if !prefixed || !ok || len(key) == 0 {
			return nil, false
		}
		keys = append(keys, key)
	}
	return keys, true
}

// headerOf answers a header's values, by its name in any case, joined by spaces, or "" where the
// request has none. A header made by hand holds a name as it was written, where net/http's holds it
// in its canonical form, so each name is matched in any case, in the order of the names.
func headerOf(header http.Header, name string) string {
	var names []string
	for written := range header {
		if strings.EqualFold(written, name) {
			names = append(names, written)
		}
	}
	sort.Strings(names)
	var values []string
	for _, written := range names {
		values = append(values, header[written]...)
	}
	return strings.Join(values, " ")
}

// signedByAny reports whether any v1 signature in the header is the HMAC of signed under any of the
// keys.
func signedByAny(keys [][]byte, header string, signed []byte) bool {
	for _, entry := range strings.Split(header, " ") {
		version, encoded, found := strings.Cut(entry, ",")
		if !found || version != webhookSignatureVersion {
			continue
		}
		signature, ok := base64Bytes(encoded)
		if !ok {
			continue
		}
		for _, key := range keys {
			mac := hmac.New(sha256.New, key)
			mac.Write(signed)
			if hmac.Equal(mac.Sum(nil), signature) {
				return true
			}
		}
	}
	return false
}

// base64Form is standard base64, padded.
var base64Form = regexp.MustCompile(`^[A-Za-z0-9+/]*={0,2}$`)

// base64Bytes answers the bytes text holds in standard, padded base64, and false where it isn't.
func base64Bytes(text string) ([]byte, bool) {
	if len(text)%4 != 0 || !base64Form.MatchString(text) {
		return nil, false
	}
	decoded, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return nil, false
	}
	return decoded, true
}
