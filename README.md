# xipsign-go

XipSign's API for Go, generated from its OpenAPI document, and a check that each webhook came from
XipSign.

## Send a document

Make a key in the [developer console](https://developer.xipsign.com/console/keys), then:

```go
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/XipHubHQ/xipsign-go"
)

func main() {
	client, err := xipsign.New(os.Getenv("XIPSIGN_KEY"))
	if err != nil {
		log.Fatal(err)
	}
	pdf, err := os.ReadFile("Closing agreement.pdf")
	if err != nil {
		log.Fatal(err)
	}

	envelope, _, err := client.DefaultAPI.CreateEnvelope(context.Background()).
		IdempotencyKey(rand.Text()).
		CreateEnvelope(xipsign.CreateEnvelope{
			Title: "Closing agreement, 12 Alder Court",
			Documents: []xipsign.CreateEnvelopeDocumentsInner{{
				Name:          "Closing agreement.pdf",
				ContentType:   "application/pdf",
				ContentBase64: base64.StdEncoding.EncodeToString(pdf),
			}},
			Recipients: []xipsign.CreateEnvelopeRecipientsInner{{
				Name:  "Jordan Reyes",
				Email: "jordan.reyes@example.com",
				Role:  xipsign.PtrString("signer"),
			}},
			ExpiresAt: time.Now().Add(30 * 24 * time.Hour),
		}).
		Execute()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(envelope.ID)
}
```

Each method of `DefaultAPI` is an operation of the API, named by its operation id, and its `Execute`
answers the result, the `*http.Response` and an `error`, but for `DeleteWebhook`, which has nothing
to answer and gives the last two.

## Verify a webhook

```go
body, err := io.ReadAll(request.Body)
if err != nil {
	return err
}
event, err := xipsign.VerifyWebhook(body, request.Header, os.Getenv("XIPSIGN_WEBHOOK_SECRET"))
```

It answers the event, or a `*WebhookVerificationError` whose `Reason` says why.
