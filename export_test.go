package xipsign

import "net/http"

// VerifyWebhookAt is the webhook check at the instant the test names, so that the cases in
// testdata/webhooks.json, each signed at a fixed time, are read as they were written.
var VerifyWebhookAt = verifyWebhookAt

// ErrUnreadable is what a call answers where the answer can't be read, so that the tests hold each
// such answer to it without repeating its words.
var ErrUnreadable = errUnreadable

// SendsThrough answers the transport under the client's bearer, which each of its requests is sent
// through, so that a test can dial with it as the client does.
func SendsThrough(client *APIClient) http.RoundTripper {
	return client.GetConfig().HTTPClient.Transport.(*bearer).next
}
