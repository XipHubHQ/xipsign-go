package xipsign_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/XipHubHQ/xipsign-go"
	"github.com/XipHubHQ/xipsign-go/internal/contract"
	"github.com/XipHubHQ/xipsign-go/internal/standin"
)

// Each of the SDK's methods sends the request the API's document asks for: its method and path on
// the document's server, the key or access token as a bearer token, the version, and every
// parameter and body as the document's schemas take them. The calls are typed by the SDK, so they
// compile only as the generated code allows, and each request they send is read against the
// document itself. The stand-in answers each with the document's own example, which the SDK reads.

const (
	exampleID = "01JF8Q4ZK3M7T2V9W5X1YH0RAB"
	key       = "xipsign_key_test_" + "a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1"
	location  = "https://files.example.com/sealed?signature=example"
)

// token is a stand-in for the access token of a connected app, made by repetition.
var token = "stand-in-" + strings.Repeat("t", 40)

// documentOf reads the API's document, as the repository holds it.
func documentOf(t *testing.T) *contract.Document {
	t.Helper()
	document, err := contract.Load("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	return document
}

// offered answers the operations the SDK offers: each that takes an org's API key or a connected
// app's access token.
func offered(document *contract.Document) []contract.Operation {
	var operations []contract.Operation
	for _, operation := range document.Operations {
		if operation.TakesKey || operation.TakesToken {
			operations = append(operations, operation)
		}
	}
	return operations
}

// bodyOf reads the document's example of a request's body into the SDK's type of it.
func bodyOf[T any](t *testing.T, example string) T {
	t.Helper()
	var body T
	if err := json.Unmarshal([]byte(example), &body); err != nil {
		t.Fatalf("the SDK doesn't read the document's example %q: %v", example, err)
	}
	return body
}

// A call makes one request of an operation, with arguments the document takes and, where it takes a
// body, the document's example of it.
type call func(t *testing.T, client *xipsign.APIClient, example string) error

var calls = map[string]call{
	"createEnvelope": func(t *testing.T, client *xipsign.APIClient, example string) error {
		_, _, err := client.DefaultAPI.CreateEnvelope(context.Background()).
			IdempotencyKey("create-1").
			CreateEnvelope(bodyOf[xipsign.CreateEnvelope](t, example)).
			Execute()
		return err
	},
	"listEnvelopes": func(_ *testing.T, client *xipsign.APIClient, _ string) error {
		_, _, err := client.DefaultAPI.ListEnvelopes(context.Background()).
			State("completed").Limit(20).StartingAfter("cursor").
			Execute()
		return err
	},
	"searchEnvelopes": func(t *testing.T, client *xipsign.APIClient, example string) error {
		_, _, err := client.DefaultAPI.SearchEnvelopes(context.Background()).
			SearchEnvelopes(bodyOf[xipsign.SearchEnvelopes](t, example)).
			Execute()
		return err
	},
	"getEnvelope": func(_ *testing.T, client *xipsign.APIClient, _ string) error {
		_, _, err := client.DefaultAPI.GetEnvelope(context.Background(), exampleID).Execute()
		return err
	},
	"getSealedCopy": func(_ *testing.T, client *xipsign.APIClient, _ string) error {
		_, _, err := client.DefaultAPI.GetSealedCopy(context.Background(), exampleID).Execute()
		return err
	},
	"voidEnvelope": func(_ *testing.T, client *xipsign.APIClient, _ string) error {
		_, _, err := client.DefaultAPI.VoidEnvelope(context.Background(), exampleID).
			IdempotencyKey("void-1").
			Execute()
		return err
	},
	"convertDocument": func(t *testing.T, client *xipsign.APIClient, example string) error {
		_, _, err := client.DefaultAPI.ConvertDocument(context.Background()).
			ConvertDocument(bodyOf[xipsign.ConvertDocument](t, example)).
			Execute()
		return err
	},
	"createSigningSession": func(t *testing.T, client *xipsign.APIClient, example string) error {
		_, _, err := client.DefaultAPI.CreateSigningSession(context.Background(), exampleID).
			IdempotencyKey("session-1").
			CreateSigningSession(bodyOf[xipsign.CreateSigningSession](t, example)).
			Execute()
		return err
	},
	"createEnvelopeFromTemplate": func(t *testing.T, client *xipsign.APIClient, example string) error {
		_, _, err := client.DefaultAPI.CreateEnvelopeFromTemplate(context.Background(), exampleID).
			IdempotencyKey("template-1").
			CreateEnvelopeFromTemplate(bodyOf[xipsign.CreateEnvelopeFromTemplate](t, example)).
			Execute()
		return err
	},
	"createDraft": func(t *testing.T, client *xipsign.APIClient, example string) error {
		_, _, err := client.DefaultAPI.CreateDraft(context.Background()).
			IdempotencyKey("draft-1").
			CreateDraft(bodyOf[xipsign.CreateDraft](t, example)).
			Execute()
		return err
	},
	"getConnection": func(_ *testing.T, client *xipsign.APIClient, _ string) error {
		_, _, err := client.DefaultAPI.GetConnection(context.Background()).Execute()
		return err
	},
	"listSigningRequests": func(_ *testing.T, client *xipsign.APIClient, _ string) error {
		_, _, err := client.DefaultAPI.ListSigningRequests(context.Background()).
			Limit(20).StartingAfter("cursor").
			Execute()
		return err
	},
	"getSigningRequest": func(_ *testing.T, client *xipsign.APIClient, _ string) error {
		_, _, err := client.DefaultAPI.GetSigningRequest(context.Background(), exampleID).Execute()
		return err
	},
	"signSigningRequest": func(t *testing.T, client *xipsign.APIClient, example string) error {
		_, _, err := client.DefaultAPI.SignSigningRequest(context.Background(), exampleID).
			IdempotencyKey("sign-1").
			SignSigningRequest(bodyOf[xipsign.SignSigningRequest](t, example)).
			Execute()
		return err
	},
	"createWebhook": func(t *testing.T, client *xipsign.APIClient, example string) error {
		_, _, err := client.DefaultAPI.CreateWebhook(context.Background()).
			IdempotencyKey("webhook-1").
			CreateWebhook(bodyOf[xipsign.CreateWebhook](t, example)).
			Execute()
		return err
	},
	"deleteWebhook": func(_ *testing.T, client *xipsign.APIClient, _ string) error {
		_, err := client.DefaultAPI.DeleteWebhook(context.Background(), exampleID).Execute()
		return err
	},
}

func TestTheSDKHasACallForEveryOperationItOffersAndNoOther(t *testing.T) {
	var ids []string
	for _, operation := range offered(documentOf(t)) {
		ids = append(ids, operation.ID)
	}
	var named []string
	for id := range calls {
		named = append(named, id)
	}
	sort.Strings(ids)
	sort.Strings(named)
	if !reflect.DeepEqual(named, ids) {
		t.Errorf("the calls are %v, and the operations offered %v", named, ids)
	}
}

func TestTheSDKNamesTheVersionTheDocumentIsTheOneXipVersionTakes(t *testing.T) {
	document := documentOf(t)
	if xipsign.APIVersion != document.Version {
		t.Errorf("APIVersion is %s, and the document %s", xipsign.APIVersion, document.Version)
	}
	for _, operation := range offered(document) {
		if refused := document.VersionRefused(operation, xipsign.APIVersion); len(refused) > 0 {
			t.Errorf("%s: %v", operation.ID, refused)
		}
	}
}

func TestEachCallSendsItsRequestAsTheDocumentAsksAndReadsItsExample(t *testing.T) {
	document := documentOf(t)
	for _, operation := range offered(document) {
		t.Run(operation.ID, func(t *testing.T) {
			made := calls[operation.ID]
			if made == nil {
				t.Fatalf("no call of %s", operation.ID)
			}
			transport := &standin.Transport{Answer: standin.Same(operation.Success, operation.Example)}
			credential := key
			if operation.TakesToken {
				credential = token
			}

			if err := made(t, clientOf(t, credential, transport), operation.RequestExample); err != nil {
				t.Fatalf("%s answered %v", operation.ID, err)
			}

			requests := transport.Requests()
			if len(requests) != 1 {
				t.Fatalf("%s sent %d requests", operation.ID, len(requests))
			}
			request := requests[0]
			if got := request.Header.Values("Authorization"); !reflect.DeepEqual(got, []string{"Bearer " + credential}) {
				t.Errorf("Authorization is %q", got)
			}
			id, refused := document.ReadRequest(request.Request, request.Body, xipsign.APIVersion)
			if id != operation.ID || len(refused) > 0 {
				t.Errorf("%s %s reads as %q, refused: %v", request.Method, request.URL, id, refused)
			}
			if refused := document.ReadAnswer(request.Request, operation.Success, []byte(operation.Example)); len(refused) > 0 {
				t.Errorf("the document's example is refused: %v", refused)
			}
		})
	}
}

func TestEachKindOfFieldIsSentAsTheDocumentTakesIt(t *testing.T) {
	// The document gives a field as one of seven kinds, each a schema of its own, and the SDK as one
	// type whose kind names it: each kind the SDK sends must fit its own schema and no other.
	document := documentOf(t)
	var fields []xipsign.CreateEnvelopeFieldsInner
	for _, kind := range []string{"signature", "initials", "date", "name", "text", "checkbox", "attachment"} {
		field := xipsign.NewCreateEnvelopeFieldsInner(kind, 1, 1, 1, 72, 640, 216, 48)
		switch kind {
		case "text":
			field.SetValue("12 Alder Court")
		case "checkbox":
			field.SetValue(true)
		case "attachment":
			// Asked for only where the checkbox before it, the sixth field, is checked.
			field.SetLabel("Proof of insurance")
			field.SetShownWhen(*xipsign.NewCreateEnvelopeFieldsInnerShownWhen(6, true))
		}
		fields = append(fields, *field)
	}
	body := bodyOf[xipsign.CreateEnvelope](t, requestExampleOf(t, document, "createEnvelope"))
	body.SetFields(fields)
	transport := &standin.Transport{Answer: standin.Same(http.StatusCreated, exampleOf(t, document, "createEnvelope"))}

	_, _, err := clientOf(t, key, transport).DefaultAPI.CreateEnvelope(context.Background()).
		IdempotencyKey("fields-1").CreateEnvelope(body).Execute()

	if err != nil {
		t.Fatal(err)
	}
	request := transport.Requests()[0]
	if _, refused := document.ReadRequest(request.Request, request.Body, xipsign.APIVersion); len(refused) > 0 {
		t.Errorf("the fields sent are refused: %v", refused)
	}
	for _, sent := range []string{`"kind":"attachment"`, `"label":"Proof of insurance"`, `"shown_when":{"checked":true,"field":6}`} {
		if !strings.Contains(string(request.Body), sent) {
			t.Errorf("the body %s lacks %s", request.Body, sent)
		}
	}
}

func TestWhatASignerFillsInAsTheySignIsSentAsTheDocumentTakesIt(t *testing.T) {
	// The document gives what a signer fills in as a field with its text or its tick, each a schema
	// of its own, and the SDK as one type that holds either. The API takes an instruction or a
	// reference beside them, so each is sent here with one of the two.
	document := documentOf(t)
	text := xipsign.NewSignSigningRequestFieldsInner(exampleID)
	text.SetText("$250,000")
	tick := xipsign.NewSignSigningRequestFieldsInner("01JF8Q4ZK3M7T2V9W5X1YH0RAB")
	tick.SetChecked(true)
	instructed := xipsign.NewSignSigningRequest()
	instructed.SetInstruction("Sign once the lender has signed.")
	referenced := xipsign.NewSignSigningRequest()
	referenced.SetReference("closing-12")
	for name, body := range map[string]*xipsign.SignSigningRequest{"instruction": instructed, "reference": referenced} {
		body.SetFields([]xipsign.SignSigningRequestFieldsInner{*text, *tick})
		body.SetTimeZone("America/New_York")
		transport := &standin.Transport{Answer: standin.Same(http.StatusOK, exampleOf(t, document, "signSigningRequest"))}

		signed, _, err := clientOf(t, token, transport).DefaultAPI.SignSigningRequest(context.Background(), exampleID).
			IdempotencyKey("sign-2").SignSigningRequest(*body).Execute()

		if err != nil {
			t.Fatal(err)
		}
		if signed.RecipientStatus != "signed" || signed.EnvelopeStatus != "sent" || signed.SignedAt.IsZero() {
			t.Errorf("the answer reads %+v", *signed)
		}
		request := transport.Requests()[0]
		if _, refused := document.ReadRequest(request.Request, request.Body, xipsign.APIVersion); len(refused) > 0 {
			t.Errorf("what was filled in is refused: %v", refused)
		}
		if !strings.Contains(string(request.Body), `"`+name+`":"`) {
			t.Errorf("the body %s lacks its %s", request.Body, name)
		}
	}
}

func TestAWebhookIsAskedForEachEventTheDocumentPosts(t *testing.T) {
	// createWebhook names events as strings, which the document limits to the webhooks it posts.
	document := documentOf(t)
	var events []string
	for name := range document.Webhooks {
		events = append(events, name)
	}
	sort.Strings(events)
	body := xipsign.NewCreateWebhook("https://hooks.example-app.com/xipsign", events)
	transport := &standin.Transport{Answer: standin.Same(http.StatusCreated, exampleOf(t, document, "createWebhook"))}

	webhook, _, err := clientOf(t, token, transport).DefaultAPI.CreateWebhook(context.Background()).
		IdempotencyKey("webhook-2").CreateWebhook(*body).Execute()

	if err != nil {
		t.Fatal(err)
	}
	request := transport.Requests()[0]
	if _, refused := document.ReadRequest(request.Request, request.Body, xipsign.APIVersion); len(refused) > 0 {
		t.Errorf("the webhook asked for is refused: %v", refused)
	}
	if webhook.ID == "" || !strings.HasPrefix(webhook.GetSecret(), "whsec_") {
		t.Errorf("the new webhook reads no id or no secret")
	}
}

func TestEachBodyTheWebhooksPostIsTypedByTheSDK(t *testing.T) {
	// Every event the document posts is one WebhookEvent, its type named in it: each event's example
	// is read into one and written back, and what the SDK writes is held to the event's schema.
	document := documentOf(t)
	if len(document.Webhooks) == 0 {
		t.Fatal("the document posts no event")
	}
	for name, schema := range document.Webhooks {
		example := document.WebhookExamples[name]
		if example == "" {
			t.Fatalf("%s: no example", name)
		}
		var event xipsign.WebhookEvent
		if err := json.Unmarshal([]byte(example), &event); err != nil {
			t.Fatalf("%s: the SDK doesn't read its example: %v", name, err)
		}
		if event.Type != name {
			t.Errorf("%s: WebhookEvent reads its type as %q", name, event.Type)
		}
		written, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		var value, sample any
		if err := json.Unmarshal(written, &value); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(example), &sample); err != nil {
			t.Fatal(err)
		}
		if refused := document.Check(schema, asInstants(t, name, value, sample), name); len(refused) > 0 {
			t.Errorf("%s as the SDK writes it is refused: %v", name, refused)
		}
	}
}

// Go writes a time with no trailing zero decimals, so each time written is held to the example's at
// its path as an instant, and the example's own string takes its place.
func asInstants(t *testing.T, path string, written, example any) any {
	t.Helper()
	switch value := written.(type) {
	case map[string]any:
		members, _ := example.(map[string]any)
		for name, member := range value {
			value[name] = asInstants(t, path+"."+name, member, members[name])
		}
	case []any:
		items, _ := example.([]any)
		for i, item := range value {
			var beside any
			if i < len(items) {
				beside = items[i]
			}
			value[i] = asInstants(t, fmt.Sprintf("%s[%d]", path, i), item, beside)
		}
	case string:
		at, err := time.Parse(time.RFC3339, value)
		if err != nil {
			break
		}
		text, _ := example.(string)
		if was, err := time.Parse(time.RFC3339, text); err != nil || !was.Equal(at) {
			t.Errorf("%s: the SDK writes %q where the example has %v", path, value, example)
			break
		}
		return text
	}
	return written
}

// The reader is held to failing too: each thing the document refuses in a request or an answer is
// refused, by name, so that a test reading the SDK's requests as fitting can fail.

// requestOf answers a request of method to address, with headers and body as they are given.
func requestOf(t *testing.T, method, address string, headers http.Header, body string) (*http.Request, []byte) {
	t.Helper()
	request, err := http.NewRequest(method, address, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header = headers
	return request, []byte(body)
}

func TestTheReaderRefusesEachThingARequestGetsWrong(t *testing.T) {
	document := documentOf(t)
	signed := func(more http.Header) http.Header {
		headers := http.Header{"Authorization": {"Bearer " + key}, "Xip-Version": {xipsign.APIVersion}}
		for name, values := range more {
			headers[name] = values
		}
		return headers
	}
	envelopes := "https://api.xipsign.com/envelopes"
	envelope := envelopes + "/" + exampleID
	untyped := with(t, requestExampleOf(t, document, "createEnvelope"), func(members map[string]any) {
		field := members["fields"].([]any)[0].(map[string]any)
		field["kind"], field["value"] = "text", true
	})
	for _, c := range []struct {
		name, method, address string
		headers               http.Header
		body                  string
		id                    string
		refused               []string
	}{
		{
			name: "a request it takes", method: "GET", address: envelopes + "?limit=100",
			headers: signed(nil), id: "listEnvelopes",
		},
		{
			name:   "no key, the version twice, a limit past the most and a parameter it doesn't take",
			method: "GET", address: envelopes + "?limit=101&color=red",
			headers: http.Header{"Xip-Version": {"2026-09-26", "2026-09-26"}}, id: "listEnvelopes",
			refused: []string{
				"Authorization is [], not one bearer key",
				`Xip-Version is ["2026-09-26" "2026-09-26"], not 2026-09-26`,
				"query limit is 101, past its maximum of 100",
				"header Xip-Version is sent 2 times",
				"query color is no parameter of listEnvelopes",
			},
		},
		{
			name:   "no idempotency key, and a body with a member it doesn't take and none it needs",
			method: "POST", address: envelopes,
			headers: signed(http.Header{"Content-Type": {"application/json"}}),
			body:    `{"colour":"red"}`, id: "createEnvelope",
			refused: []string{
				"header Idempotency-Key is missing",
				"body.colour is no member it takes",
				"body.title is missing",
				"body.documents is missing",
				"body.recipients is missing",
				"body.expires_at is missing",
			},
		},
		{
			name:   "a field whose value fits no kind",
			method: "POST", address: envelopes,
			headers: signed(http.Header{"Content-Type": {"application/json"}, "Idempotency-Key": {"fields-1"}}),
			body:    untyped, id: "createEnvelope",
			refused: []string{"body.fields[0] fits 0 of its oneOf, not one"},
		},
		{
			name: "a body where the operation takes none", method: "GET", address: envelope,
			headers: signed(nil), body: "{}", id: "getEnvelope",
			refused: []string{"a body the operation takes none of"},
		},
		{
			name: "another server", method: "GET", address: "https://api.example.com/envelopes/" + exampleID, headers: signed(nil),
			refused: []string{"GET https://api.example.com/envelopes/" + exampleID + " is no operation of the document"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			request, body := requestOf(t, c.method, c.address, c.headers, c.body)
			id, refused := document.ReadRequest(request, body, xipsign.APIVersion)
			if id != c.id || !reflect.DeepEqual(refused, c.refused) {
				t.Errorf("read as %q, refused %q; not %q, refused %q", id, refused, c.id, c.refused)
			}
		})
	}
}

func TestTheReaderRefusesEachThingAnAnswerGetsWrong(t *testing.T) {
	document := documentOf(t)
	envelope := "https://api.xipsign.com/envelopes/" + exampleID
	titled := with(t, exampleOf(t, document, "getEnvelope"), func(members map[string]any) { members["title"] = 5 })
	archived := with(t, exampleOf(t, document, "getEnvelope"), func(members map[string]any) { members["status"] = "archived" })
	halved := with(t, exampleOf(t, document, "getSealedCopy"), func(members map[string]any) { members["size_bytes"] = 1.5 })
	for _, c := range []struct {
		name, address string
		status        int
		answer        string
		refused       []string
	}{
		{
			name: "a title that is a number", address: envelope, status: http.StatusOK, answer: titled,
			refused: []string{"answer.title is integer, not string"},
		},
		{
			name: "an envelope's status the document doesn't list", address: envelope, status: http.StatusOK, answer: archived,
			refused: []string{"answer.status is archived, none of [sent signed completed expired voided declined]"},
		},
		{
			name: "a size that is no whole number", address: envelope + "/sealed-copy", status: http.StatusOK, answer: halved,
			refused: []string{"answer.size_bytes is number, not integer"},
		},
		{
			name: "a status the operation doesn't give", address: envelope, status: http.StatusTeapot,
			refused: []string{"getEnvelope gives no 418"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			request, _ := requestOf(t, "GET", c.address, http.Header{}, "")
			if refused := document.ReadAnswer(request, c.status, []byte(c.answer)); !reflect.DeepEqual(refused, c.refused) {
				t.Errorf("refused %q, not %q", refused, c.refused)
			}
		})
	}
}

func TestTheReaderRefusesASchemaKeywordItDoesntRead(t *testing.T) {
	schema := map[string]any{"allOf": []any{map[string]any{"type": "string"}}}
	want := []string{"value: the contract reads no allOf, which its schema gives"}
	if refused := documentOf(t).Check(schema, "text", "value"); !reflect.DeepEqual(refused, want) {
		t.Errorf("refused %q, not %q", refused, want)
	}
}
