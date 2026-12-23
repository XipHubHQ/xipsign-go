// Package xipsign calls XipSign's API, and checks that a webhook came from XipSign.
//
// Make a client from your API key:
//
//	client, err := xipsign.New(os.Getenv("XIPSIGN_KEY"))
//	if err != nil {
//		log.Fatal(err)
//	}
//	envelope, _, err := client.DefaultAPI.GetEnvelope(ctx, id).Execute()
//
// Each request carries your key, or a connected app's access token in its place, and the version of
// the API this SDK is generated from, APIVersion.
// Where the API refuses a request, its error is a *GenericOpenAPIError whose Model is the API's
// refusal, an APIError.
//
// VerifyWebhook answers the event a webhook carries, once its signature is XipSign's under your
// signing secret.
package xipsign
