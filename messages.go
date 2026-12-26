package xipsign

// The SDK's own messages, each what happened and what to do. Their text never holds a key, a
// secret, a signature or any of an answer.
const (
	// messageAPIKeyMissing is ErrNoAPIKey's: New was given no key a request can carry.
	messageAPIKeyMissing = "XipSign needs your API key or access token: xipsign.New(apiKey). Make a key at " + apiKeysURL + "."
	// messageNotHTTPS is ErrNotHTTPS's: WithBaseURL named an address the key would go to in the clear.
	messageNotHTTPS = "WithBaseURL needs an https address."
	// messageAnswerUnreadable is a call's error where the answer can't be read as the API's.
	messageAnswerUnreadable = "The answer couldn't be read."
	// messageWebhookUnverified is WebhookVerificationError's: VerifyWebhook was given a request
	// XipSign didn't sign with your secret.
	messageWebhookUnverified = "XipSign couldn't verify this webhook. Don't act on it."
)
