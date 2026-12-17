package xipsign_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/XipHubHQ/xipsign-go"
)

// A webhookCase is one case of testdata/webhooks.json: the secrets, a request's headers and body, the
// instant it is read at and the tolerance where it isn't the default, and the event it answers or
// the reason it is refused for. Another language's check reads the same file.
type webhookCase struct {
	Name             string            `json:"name"`
	Secrets          []string          `json:"secrets"`
	Headers          map[string]string `json:"headers"`
	Body             string            `json:"body"`
	Now              int64             `json:"now"`
	ToleranceSeconds *int64            `json:"tolerance_seconds"`
	Event            *struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	} `json:"event"`
	Reason string `json:"reason"`
}

// webhookCases reads the cases the check is held to.
func webhookCases(t *testing.T) []webhookCase {
	t.Helper()
	data, err := os.ReadFile("testdata/webhooks.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []webhookCase `json:"cases"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) == 0 {
		t.Fatal("testdata/webhooks.json holds no case")
	}
	return file.Cases
}

// headersOf answers a case's headers twice: by their canonical names, as net/http hands a server
// them, and as written, as a map a caller makes by hand holds them.
func headersOf(c webhookCase) []http.Header {
	canonical, written := http.Header{}, http.Header{}
	for name, value := range c.Headers {
		canonical.Set(name, value)
		written[name] = []string{value}
	}
	return []http.Header{canonical, written}
}

func TestEachWebhookCaseIsTakenOrRefusedForItsReason(t *testing.T) {
	for _, c := range webhookCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			tolerance := xipsign.WebhookTolerance
			if c.ToleranceSeconds != nil {
				tolerance = time.Duration(*c.ToleranceSeconds) * time.Second
			}
			for _, header := range headersOf(c) {
				event, err := xipsign.VerifyWebhookAt(time.Unix(c.Now, 0), []byte(c.Body), header, tolerance, c.Secrets)
				if c.Event != nil {
					if err != nil || event == nil || event.ID != c.Event.ID || event.Type != c.Event.Type {
						t.Errorf("answered %v and %v, not the event %s of %s", event, err, c.Event.ID, c.Event.Type)
					}
					continue
				}
				var refused *xipsign.WebhookVerificationError
				if !errors.As(err, &refused) || event != nil || string(refused.Reason) != c.Reason {
					t.Errorf("answered %v and %v, not a refusal for %s", event, err, c.Reason)
				}
			}
		})
	}
}

func TestARefusalSaysOneThingAndQuotesNothingOfTheRequest(t *testing.T) {
	said := map[string]bool{}
	for _, c := range webhookCases(t) {
		if c.Event != nil {
			continue
		}
		tolerance := xipsign.WebhookTolerance
		if c.ToleranceSeconds != nil {
			tolerance = time.Duration(*c.ToleranceSeconds) * time.Second
		}
		_, err := xipsign.VerifyWebhookAt(time.Unix(c.Now, 0), []byte(c.Body), headersOf(c)[0], tolerance, c.Secrets)
		if err == nil {
			t.Fatalf("%s: taken", c.Name)
		}
		said[err.Error()] = true
		quoted := append([]string{c.Body}, c.Secrets...)
		for _, value := range c.Headers {
			quoted = append(quoted, value)
		}
		for _, value := range quoted {
			if len(value) > 3 && strings.Contains(err.Error(), value) {
				t.Errorf("%s: the refusal quotes %q", c.Name, value)
			}
		}
	}
	if len(said) != 1 {
		t.Errorf("the refusals say %d things, not one", len(said))
	}
}

// signedAt answers a request's headers for body, signed under key as XipSign signs one, at the
// instant given.
func signedAt(at time.Time, key []byte, body string) http.Header {
	id, timestamp := "msg_stand-in", strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + timestamp + "." + body))
	header := http.Header{}
	header.Set("webhook-id", id)
	header.Set("webhook-timestamp", timestamp)
	header.Set("webhook-signature", "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	return header
}

// takenBody answers the body of the first case the check takes, an event as XipSign sends one.
func takenBody(t *testing.T) string {
	t.Helper()
	for _, c := range webhookCases(t) {
		if c.Event != nil {
			return c.Body
		}
	}
	t.Fatal("testdata/webhooks.json holds no case the check takes")
	return ""
}

func TestVerifyWebhookTakesARequestSignedNowAndNotOneSignedAnHourAgo(t *testing.T) {
	key := []byte(strings.Repeat("k", 32))
	secret := "whsec_" + base64.StdEncoding.EncodeToString(key)
	body := takenBody(t)

	event, err := xipsign.VerifyWebhook([]byte(body), signedAt(time.Now(), key, body), secret)
	if err != nil || event == nil {
		t.Fatalf("a request signed now answered %v and %v", event, err)
	}

	_, err = xipsign.VerifyWebhook([]byte(body), signedAt(time.Now().Add(-time.Hour), key, body), secret)
	var refused *xipsign.WebhookVerificationError
	if !errors.As(err, &refused) || refused.Reason != xipsign.WebhookTimestampOutsideTolerance {
		t.Errorf("a request signed an hour ago answered %v", err)
	}
}

func TestVerifyWebhookWithToleranceTakesTheToleranceGiven(t *testing.T) {
	key := []byte(strings.Repeat("k", 32))
	secret := "whsec_" + base64.StdEncoding.EncodeToString(key)
	body := takenBody(t)
	header := signedAt(time.Now().Add(-10*time.Minute), key, body)

	if _, err := xipsign.VerifyWebhook([]byte(body), header, secret); err == nil {
		t.Errorf("a request signed ten minutes ago was taken with the default tolerance")
	}
	if _, err := xipsign.VerifyWebhookWithTolerance([]byte(body), header, 15*time.Minute, secret); err != nil {
		t.Errorf("a request signed ten minutes ago answered %v with a tolerance of fifteen", err)
	}
	_, err := xipsign.VerifyWebhookWithTolerance([]byte(body), header, -time.Second, secret)
	var refused *xipsign.WebhookVerificationError
	if !errors.As(err, &refused) || refused.Reason != xipsign.WebhookToleranceInvalid {
		t.Errorf("a tolerance below 0 answered %v", err)
	}
}
