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

// directDialTimeout is how long the transport of the SDK's own, which a client with an http base
// sends through, waits for a connection: Go's own default transport's 30 seconds.
const directDialTimeout = 30 * time.Second

// directIdleTimeout is how long that transport keeps a connection no request is using before it
// closes it: Go's own default transport's 90 seconds.
const directIdleTimeout = 90 * time.Second
