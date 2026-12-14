package xipsign

// VerifyWebhookAt is the webhook check at the instant the test names, so that the cases in
// testdata/webhooks.json, each signed at a fixed time, are read as they were written.
var VerifyWebhookAt = verifyWebhookAt

// ErrUnreadable is what a call answers where the answer can't be read, so that the tests hold each
// such answer to it without repeating its words.
var ErrUnreadable = errUnreadable
