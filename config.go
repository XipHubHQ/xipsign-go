package xipsign

import "time"

// The SDK's defaults: the one place each is set, which the code and its tests read, and which a
// call may replace with a value of its own.

// WebhookTolerance is how far a webhook's webhook-timestamp may be from now, either way, for
// VerifyWebhook to take it, unless VerifyWebhookWithTolerance is given its own: Standard Webhooks'
// five minutes.
const WebhookTolerance = 5 * time.Minute

// apiKeysURL is where a key is made: the developer console's Keys, which the message for a missing
// key names.
const apiKeysURL = "https://developer.xipsign.com/console/keys"
