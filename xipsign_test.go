package xipsign_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XipHubHQ/xipsign-go"
	"github.com/XipHubHQ/xipsign-go/internal/contract"
	"github.com/XipHubHQ/xipsign-go/internal/standin"
)

// clientOf answers a client of apiKey whose every request goes to the stand-in.
func clientOf(t *testing.T, apiKey string, transport *standin.Transport, options ...xipsign.Option) *xipsign.APIClient {
	t.Helper()
	client, err := xipsign.New(apiKey, append([]xipsign.Option{xipsign.WithHTTPClient(transport.Client())}, options...)...)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// exampleOf answers the document's example of an operation's answer.
func exampleOf(t *testing.T, document *contract.Document, id string) string {
	t.Helper()
	for _, operation := range document.Operations {
		if operation.ID == id && operation.Example != "" {
			return operation.Example
		}
	}
	t.Fatalf("the document gives no example of %s", id)
	return ""
}

// requestExampleOf answers the document's example of the body an operation takes.
func requestExampleOf(t *testing.T, document *contract.Document, id string) string {
	t.Helper()
	for _, operation := range document.Operations {
		if operation.ID == id && operation.RequestExample != "" {
			return operation.RequestExample
		}
	}
	t.Fatalf("the document gives no example of the body %s takes", id)
	return ""
}

// with answers a JSON object with change made to its members.
func with(t *testing.T, object string, change func(members map[string]any)) string {
	t.Helper()
	var members map[string]any
	if err := json.Unmarshal([]byte(object), &members); err != nil {
		t.Fatal(err)
	}
	change(members)
	data, err := json.Marshal(members)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// read asks the API for the example envelope through client.
func read(t *testing.T, client *xipsign.APIClient) (*xipsign.Envelope, *http.Response, error) {
	t.Helper()
	return client.DefaultAPI.GetEnvelope(context.Background(), exampleID).Execute()
}

// answeringEnvelope is a stand-in that answers every request with the document's example envelope.
func answeringEnvelope(t *testing.T) *standin.Transport {
	t.Helper()
	return &standin.Transport{Answer: standin.Same(http.StatusOK, exampleOf(t, documentOf(t), "getEnvelope"))}
}

func TestNewRefusesToStartWithoutAKeyARequestCanCarry(t *testing.T) {
	for _, apiKey := range []string{"", "   ", "\t", "a key\nand a line", "a key\x00"} {
		client, err := xipsign.New(apiKey)
		if !errors.Is(err, xipsign.ErrNoAPIKey) || client != nil {
			t.Errorf("New(%q) answered %v and %v, not ErrNoAPIKey", apiKey, client, err)
		}
	}
}

func TestNewRefusesABaseURLThatIsNotHTTPS(t *testing.T) {
	for _, address := range []string{
		"http://api.xipsign.com", "ftp://api.xipsign.com", "api.xipsign.com", "http://localhost.example.com:8080",
	} {
		client, err := xipsign.New(key, xipsign.WithBaseURL(address))
		if !errors.Is(err, xipsign.ErrNotHTTPS) || client != nil {
			t.Errorf("New with %s answered %v and %v, not ErrNotHTTPS", address, client, err)
		}
	}
}

func TestNewTakesAnHTTPSBaseURLAndOneOnLocalhost(t *testing.T) {
	for _, address := range []string{
		"https://api.xipsign.com", "http://localhost:8080", "http://127.0.0.1:8080", "http://[::1]:8080",
	} {
		if _, err := xipsign.New(key, xipsign.WithBaseURL(address)); err != nil {
			t.Errorf("New with %s answered %v", address, err)
		}
	}
}

func TestNewSkipsANilOptionAndRefusesOptionsThatLeaveNoServer(t *testing.T) {
	client, err := xipsign.New(key, nil)
	if err != nil || client == nil {
		t.Errorf("New with a nil Option answered %v and %v", client, err)
	}

	emptied := func(cfg *xipsign.Configuration) { cfg.Servers = cfg.Servers[:0] }
	for name, options := range map[string][]xipsign.Option{
		"an http base URL after a nil Option": {nil, xipsign.WithBaseURL("http://api.xipsign.com")},
		"no server":                           {emptied},
		"no server after a nil Option":        {nil, emptied},
	} {
		client, err := xipsign.New(key, options...)
		if !errors.Is(err, xipsign.ErrNotHTTPS) || client != nil {
			t.Errorf("New with %s answered %v and %v, not ErrNotHTTPS", name, client, err)
		}
	}
}

func TestNewSendsToTheAPIsOwnAddressUnlessGivenAnother(t *testing.T) {
	for _, c := range []struct {
		options []xipsign.Option
		want    string
	}{
		{want: "https://api.xipsign.com/envelopes/" + exampleID},
		{
			options: []xipsign.Option{xipsign.WithBaseURL("https://api.example.com/")},
			want:    "https://api.example.com/envelopes/" + exampleID,
		},
	} {
		transport := answeringEnvelope(t)
		if _, _, err := read(t, clientOf(t, key, transport, c.options...)); err != nil {
			t.Fatal(err)
		}
		request := transport.Requests()[0]
		if got := request.URL.String(); got != c.want {
			t.Errorf("the request went to %s, not %s", got, c.want)
		}
		if got := request.Header.Get("Authorization"); got != "Bearer "+key {
			t.Errorf("Authorization to %s is %q", c.want, got)
		}
	}
}

func TestTheKeyGoesToTheAPIsAddressAlone(t *testing.T) {
	transport := answeringEnvelope(t)
	client := clientOf(t, key, transport)

	for _, address := range []string{"https://files.example.com/sealed", "http://api.xipsign.com/envelopes"} {
		response, err := client.GetConfig().HTTPClient.Get(address)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
	}

	for _, request := range transport.Requests() {
		if got := request.Header.Values("Authorization"); len(got) > 0 {
			t.Errorf("a request to %s carries Authorization", request.URL)
		}
	}
}

func TestNoResponseCarriesTheKey(t *testing.T) {
	moved := &standin.Transport{
		Answer: standin.Same(http.StatusFound, ""),
		Header: http.Header{"Location": {location}},
	}
	_, envelope, err := read(t, clientOf(t, key, answeringEnvelope(t)))
	if err != nil {
		t.Fatal(err)
	}
	_, redirect, err := read(t, clientOf(t, key, moved))
	if redirect == nil || err == nil {
		t.Fatalf("a redirect answered %v and %v", redirect, err)
	}

	for _, response := range []*http.Response{envelope, redirect} {
		if got := response.Request.Header.Values("Authorization"); len(got) > 0 {
			t.Errorf("the request on the response from %s carries Authorization", response.Request.URL)
		}
	}
}

func TestEachClientKeepsItsKeyToItself(t *testing.T) {
	a, b := answeringEnvelope(t), answeringEnvelope(t)
	first, second := clientOf(t, "key-a", a), clientOf(t, "key-b", b)

	for _, client := range []*xipsign.APIClient{first, second} {
		if _, _, err := read(t, client); err != nil {
			t.Fatal(err)
		}
	}

	for transport, want := range map[*standin.Transport]string{a: "Bearer key-a", b: "Bearer key-b"} {
		requests := transport.Requests()
		if len(requests) != 1 {
			t.Fatalf("%d requests went where one should have", len(requests))
		}
		if got := requests[0].Header.Values("Authorization"); !reflect.DeepEqual(got, []string{want}) {
			t.Errorf("Authorization is %q, not %q", got, want)
		}
	}
}

func TestNothingPrintedOfAClientShowsItsKey(t *testing.T) {
	transport := answeringEnvelope(t)
	client := clientOf(t, key, transport)
	if _, _, err := read(t, client); err != nil {
		t.Fatal(err)
	}
	config := client.GetConfig()

	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		for _, value := range []any{client, *client, config, *config, config.HTTPClient, *config.HTTPClient, config.HTTPClient.Transport} {
			if printed := fmt.Sprintf(format, value); strings.Contains(printed, key) {
				t.Errorf("%s of a %T shows the key", format, value)
			}
		}
	}
}

func TestNewLeavesTheClientItIsGivenAsItWas(t *testing.T) {
	transport := answeringEnvelope(t)
	given := transport.Client()

	if _, err := xipsign.New(key, xipsign.WithHTTPClient(given)); err != nil {
		t.Fatal(err)
	}

	if given.Transport != http.RoundTripper(transport) || given.CheckRedirect != nil {
		t.Errorf("the client given was changed")
	}
}

// localAPI is an API on this machine: an httptest server that answers every request with the
// document's example envelope and keeps the Authorization each request carried.
type localAPI struct {
	*httptest.Server
	mu    sync.Mutex
	heard []string
}

// startLocalAPI starts an API on this machine, which closes when the test ends.
func startLocalAPI(t *testing.T) *localAPI {
	t.Helper()
	envelope := exampleOf(t, documentOf(t), "getEnvelope")
	here := &localAPI{}
	here.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		here.mu.Lock()
		here.heard = append(here.heard, r.Header.Get("Authorization"))
		here.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, envelope)
	}))
	t.Cleanup(here.Close)
	return here
}

// Heard answers the Authorization of each request the API on this machine was sent, in its order.
func (here *localAPI) Heard() []string {
	here.mu.Lock()
	defer here.mu.Unlock()
	return append([]string(nil), here.heard...)
}

// errRecorded is what a recorder answers each request with.
var errRecorded = errors.New("the recorder takes no request further")

// recorder is a transport that counts each request it is given and answers it with errRecorded, so
// that a request that reaches it is seen and goes no further.
type recorder struct{ given atomic.Int32 }

// RoundTrip counts the request and answers errRecorded.
func (r *recorder) RoundTrip(request *http.Request) (*http.Response, error) {
	r.given.Add(1)
	return refuse(request)
}

// refuse closes the request's body, as a transport must, and answers errRecorded.
func refuse(request *http.Request) (*http.Response, error) {
	if request.Body != nil {
		request.Body.Close()
	}
	return nil, errRecorded
}

// funcTransport is a transport made of a func, which Go can't compare.
type funcTransport func(*http.Request) (*http.Response, error)

// RoundTrip calls the func.
func (f funcTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

// counting answers a funcTransport that counts each request it is given in given and answers it
// with errRecorded.
func counting(given *atomic.Int32) funcTransport {
	return func(request *http.Request) (*http.Response, error) {
		given.Add(1)
		return refuse(request)
	}
}

// structTransport is a transport held by value with a func in it, so that Go can't compare it: it
// counts each request it is given and answers it with errRecorded.
type structTransport struct {
	given *atomic.Int32
	_     func()
}

// RoundTrip counts the request and answers errRecorded.
func (s structTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	s.given.Add(1)
	return refuse(request)
}

// swapDefaults puts transport in http.DefaultTransport and client in http.DefaultClient, as any
// code in a program can, until the test ends.
func swapDefaults(t *testing.T, transport http.RoundTripper, client *http.Client) {
	t.Helper()
	savedTransport, savedClient := http.DefaultTransport, http.DefaultClient
	http.DefaultTransport, http.DefaultClient = transport, client
	t.Cleanup(func() { http.DefaultTransport, http.DefaultClient = savedTransport, savedClient })
}

// clientWith answers a client of the test's key, made with options alone.
func clientWith(t *testing.T, options ...xipsign.Option) *xipsign.APIClient {
	t.Helper()
	client, err := xipsign.New(key, options...)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestOverHTTPNoneOfGosDefaultsCarriesTheKey(t *testing.T) {
	here := startLocalAPI(t)
	transport, client := &recorder{}, &recorder{}
	swapDefaults(t, transport, &http.Client{Transport: client})

	for name, given := range map[string][]xipsign.Option{
		"no client":                         nil,
		"a client with no Transport":        {xipsign.WithHTTPClient(&http.Client{})},
		"http.DefaultClient":                {xipsign.WithHTTPClient(http.DefaultClient)},
		"a client of http.DefaultTransport": {xipsign.WithHTTPClient(&http.Client{Transport: http.DefaultTransport})},
	} {
		before := len(here.Heard())
		if _, _, err := read(t, clientWith(t, append(given, xipsign.WithBaseURL(here.URL))...)); err != nil {
			t.Fatalf("over http with %s: %v", name, err)
		}
		if heard := here.Heard()[before:]; !reflect.DeepEqual(heard, []string{"Bearer " + key}) {
			t.Errorf("over http with %s, the API on this machine heard %d requests, not the one with the key", name, len(heard))
		}
	}
	if transport.given.Load() != 0 || client.given.Load() != 0 {
		t.Errorf("over http, Go's default transport was sent %d requests and its default client %d", transport.given.Load(), client.given.Load())
	}

	// The other half: over https, as before, a client with no Transport sends through
	// http.DefaultTransport, and no client given through a copy of http.DefaultClient, so each
	// recorder sees the one request that reaches it.
	for name, given := range map[string][]xipsign.Option{
		"no client":                  nil,
		"a client with no Transport": {xipsign.WithHTTPClient(&http.Client{})},
	} {
		if _, _, err := read(t, clientWith(t, given...)); !errors.Is(err, errRecorded) {
			t.Errorf("over https with %s: %v", name, err)
		}
	}
	if transport.given.Load() != 1 || client.given.Load() != 1 {
		t.Errorf("over https, Go's default transport was sent %d requests and its default client %d, not one each", transport.given.Load(), client.given.Load())
	}
}

func TestOverHTTPATransportGivenCarriesTheKey(t *testing.T) {
	here := startLocalAPI(t)
	transport := answeringEnvelope(t)

	if _, _, err := read(t, clientOf(t, key, transport, xipsign.WithBaseURL(here.URL))); err != nil {
		t.Fatal(err)
	}
	requests := transport.Requests()
	if len(requests) != 1 || requests[0].Header.Get("Authorization") != "Bearer "+key {
		t.Errorf("the Transport given was sent %d requests, not the one with the key", len(requests))
	}

	// The other half: the API on this machine heard none of it, and hears the request of a client
	// with no Transport.
	if heard := here.Heard(); len(heard) != 0 {
		t.Errorf("the API on this machine heard %d requests the Transport given should have carried", len(heard))
	}
	if _, _, err := read(t, clientWith(t, xipsign.WithHTTPClient(&http.Client{}), xipsign.WithBaseURL(here.URL))); err != nil {
		t.Fatal(err)
	}
	if heard := here.Heard(); len(heard) != 1 {
		t.Errorf("a client with no Transport reached the API on this machine %d times, not once", len(heard))
	}
}

func TestOverHTTPGosDefaultTransportCarriesNoKeyWhereGoCantCompareIt(t *testing.T) {
	here := startLocalAPI(t)
	var global, own atomic.Int32
	swapDefaults(t, counting(&global), http.DefaultClient)

	if _, _, err := read(t, clientWith(t, xipsign.WithHTTPClient(&http.Client{Transport: http.DefaultTransport}), xipsign.WithBaseURL(here.URL))); err != nil {
		t.Fatalf("over http with Go's default transport made of a func: %v", err)
	}
	if heard := here.Heard(); !reflect.DeepEqual(heard, []string{"Bearer " + key}) {
		t.Errorf("the API on this machine heard %d requests, not the one with the key", len(heard))
	}
	if global.Load() != 0 {
		t.Errorf("Go's default transport, made of a func, was sent %d requests over http", global.Load())
	}

	// The other half: a transport of the caller's own, of another type Go can't compare either, is
	// the caller's, and carries the request.
	if _, _, err := read(t, clientWith(t, xipsign.WithHTTPClient(&http.Client{Transport: structTransport{given: &own}}), xipsign.WithBaseURL(here.URL))); !errors.Is(err, errRecorded) {
		t.Errorf("over http with a transport of the caller's own: %v", err)
	}
	if own.Load() != 1 {
		t.Errorf("a transport of the caller's own was sent %d requests, not one", own.Load())
	}
}

func TestOverHTTPLocalhostIsLookedUpByAResolverOfTheSDKsOwn(t *testing.T) {
	here := startLocalAPI(t)
	_, port, err := net.SplitHostPort(here.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	address := net.JoinHostPort("localhost", port)
	client := clientWith(t, xipsign.WithBaseURL("http://"+address))
	transport, ok := xipsign.SendsThrough(client).(*http.Transport)
	if !ok || transport.Proxy != nil {
		t.Fatalf("over http the client sends through a %T, not a transport of the SDK's own that asks no proxy", xipsign.SendsThrough(client))
	}

	// net.DefaultResolver set to nil, which no lookup that reads it survives, so that a lookup of
	// localhost that reads it fails, whatever the machine's hosts file holds.
	saved := net.DefaultResolver
	net.DefaultResolver = nil
	t.Cleanup(func() { net.DefaultResolver = saved })

	// The other half: a dialer of Go's own reads net.DefaultResolver, and here can't reach localhost.
	if dials((&net.Dialer{}).DialContext, address) {
		t.Fatal("a dialer of Go's own reached localhost with net.DefaultResolver nil, so this spec can't see a lookup that reads it")
	}
	if !dials(transport.DialContext, address) {
		t.Fatal("the SDK's own transport couldn't reach localhost with net.DefaultResolver nil")
	}
	if _, _, err := read(t, client); err != nil {
		t.Fatalf("a request over http to localhost answered %v", err)
	}
	if heard := here.Heard(); !reflect.DeepEqual(heard, []string{"Bearer " + key}) {
		t.Errorf("the API on this machine heard %d requests, not the one with the key", len(heard))
	}
}

// dials reports whether dial connects to address over TCP, a dial that panics counting as one that
// doesn't.
func dials(dial func(ctx context.Context, network, address string) (net.Conn, error), address string) (connected bool) {
	defer func() {
		if recover() != nil {
			connected = false
		}
	}()
	conn, err := dial(context.Background(), "tcp", address)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func TestARedirectIsAnsweredAsItsStatusAndNotFollowed(t *testing.T) {
	transport := &standin.Transport{
		Answer: standin.Same(http.StatusFound, ""),
		Header: http.Header{"Location": {location}},
	}

	envelope, response, err := read(t, clientOf(t, key, transport))

	var refused *xipsign.GenericOpenAPIError
	if envelope != nil || !errors.As(err, &refused) || !strings.HasPrefix(err.Error(), "302") || strings.Contains(err.Error(), "signature") {
		t.Errorf("the redirect answered %v and %v", envelope, err)
	}
	if response == nil || response.StatusCode != http.StatusFound || response.Header.Get("Location") != location {
		t.Errorf("the response is %v, not the 302 to its address", response)
	}
	if requests := transport.Requests(); len(requests) != 1 {
		t.Errorf("%d requests were sent, so the redirect was followed", len(requests))
	}
}

func TestEachRequestNamesTheVersionTheSDKIsGeneratedFrom(t *testing.T) {
	transport := answeringEnvelope(t)
	if _, _, err := read(t, clientOf(t, key, transport)); err != nil {
		t.Fatal(err)
	}
	if got := transport.Requests()[0].Header.Values("Xip-Version"); !reflect.DeepEqual(got, []string{xipsign.APIVersion}) {
		t.Errorf("Xip-Version is %q, not %q", got, xipsign.APIVersion)
	}
}

func TestARefusalIsTheAPIsOwnError(t *testing.T) {
	refusal := `{"error":{"code":"unauthorized","message":"stand-in","request_id":"` + exampleID + `"}}`
	transport := &standin.Transport{Answer: standin.Same(http.StatusUnauthorized, refusal)}

	envelope, response, err := read(t, clientOf(t, key, transport))

	if envelope != nil {
		t.Errorf("a refusal answered %v", envelope)
	}
	if response == nil || response.StatusCode != http.StatusUnauthorized {
		t.Errorf("the response is %v, not the 401", response)
	}
	var refused *xipsign.GenericOpenAPIError
	if !errors.As(err, &refused) {
		t.Fatalf("the error is %T, %v, not a *GenericOpenAPIError", err, err)
	}
	apiErr, ok := refused.Model().(xipsign.APIError)
	if !ok {
		t.Fatalf("its model is %T, not an APIError", refused.Model())
	}
	if apiErr.Error.Code != "unauthorized" || apiErr.Error.RequestID != exampleID {
		t.Errorf("the refusal reads %+v", apiErr.Error)
	}
	if string(refused.Body()) != refusal {
		t.Errorf("the refusal's body is %q", refused.Body())
	}
}

func TestWhatTheAPIChecksIsLeftToTheAPI(t *testing.T) {
	refusal := `{"error":{"code":"invalid_request","message":"stand-in","request_id":"` + exampleID + `"}}`
	transport := &standin.Transport{Answer: standin.Same(http.StatusBadRequest, refusal)}
	create := clientOf(t, key, transport).DefaultAPI.CreateEnvelope
	body := bodyOf[xipsign.CreateEnvelope](t, requestExampleOf(t, documentOf(t), "createEnvelope"))
	long := strings.Repeat("k", 256)

	for _, request := range []xipsign.ApiCreateEnvelopeRequest{
		create(context.Background()),
		create(context.Background()).IdempotencyKey("").CreateEnvelope(body),
		create(context.Background()).IdempotencyKey(long).CreateEnvelope(body),
	} {
		_, _, err := request.Execute()

		var refused *xipsign.GenericOpenAPIError
		if !errors.As(err, &refused) {
			t.Fatalf("the error is %T, %v, not a *GenericOpenAPIError", err, err)
		}
		if apiErr, ok := refused.Model().(xipsign.APIError); !ok || apiErr.Error.Code != "invalid_request" {
			t.Errorf("the error's model is %v, not the API's refusal", refused.Model())
		}
	}

	sent := transport.Requests()
	if len(sent) != 3 {
		t.Fatalf("%d requests were sent, not 3", len(sent))
	}
	if got := sent[0].Header.Values("Idempotency-Key"); len(got) > 0 || len(sent[0].Body) > 0 {
		t.Errorf("a call with no key and no body sent the key %q and the body %q", got, sent[0].Body)
	}
	for i, want := range []string{"", long} {
		if got := sent[i+1].Header.Values("Idempotency-Key"); !reflect.DeepEqual(got, []string{want}) {
			t.Errorf("the key %q was sent as %q", want, got)
		}
	}
}

func TestAnErrorThatIsNoRefusalKeepsItsStatusLineAndNothingOfTheAnswer(t *testing.T) {
	for name, answer := range map[string]struct {
		status     int
		kind, body string
	}{
		"a page":               {http.StatusBadGateway, "text/html", "<html>signature=example</html>"},
		"no JSON":              {http.StatusUnauthorized, "application/json", "<html>signature=example</html>"},
		"no error member":      {http.StatusUnauthorized, "application/json", `{"signature":"example"}`},
		"an undocumented one":  {http.StatusTeapot, "application/json", `{"signature":"example"}`},
		"a redirect not asked": {http.StatusNotModified, "text/plain", "signature=example"},
	} {
		transport := &standin.Transport{
			Answer: standin.Same(answer.status, answer.body),
			Header: http.Header{"Content-Type": {answer.kind}},
		}

		_, _, err := read(t, clientOf(t, key, transport))

		var refused *xipsign.GenericOpenAPIError
		if !errors.As(err, &refused) {
			t.Fatalf("%s: the error is %T, %v", name, err, err)
		}
		if !strings.HasPrefix(err.Error(), strconv.Itoa(answer.status)) || strings.Contains(err.Error(), "signature") {
			t.Errorf("%s: the error says %q", name, err)
		}
		if len(refused.Body()) > 0 || refused.Model() != nil {
			t.Errorf("%s: the error keeps a body of %d bytes and a model %v", name, len(refused.Body()), refused.Model())
		}
	}
}

func TestAnAnswerThatGainsAMemberAndAValueIsReadAndCarriesThemThrough(t *testing.T) {
	// An answer the API gives after the SDK was made may hold a member, or a value of a set, the SDK
	// has never seen. Here the envelope gains `starred`, and its status is one the SDK doesn't know.
	gained := with(t, exampleOf(t, documentOf(t), "getEnvelope"), func(members map[string]any) {
		members["starred"] = true
		members["status"] = "archived"
	})
	transport := &standin.Transport{Answer: standin.Same(http.StatusOK, gained)}

	envelope, _, err := read(t, clientOf(t, key, transport))

	if err != nil {
		t.Fatalf("an answer that gained a member was refused: %v", err)
	}
	if envelope.Status != "archived" || envelope.AdditionalProperties["starred"] != true {
		t.Errorf("the new value reads %q and the new member %v", envelope.Status, envelope.AdditionalProperties["starred"])
	}
}

func TestASizePast32BitsIsRead(t *testing.T) {
	const size int64 = 5 << 30
	large := with(t, exampleOf(t, documentOf(t), "getSealedCopy"), func(members map[string]any) {
		members["size_bytes"] = size
	})
	transport := &standin.Transport{Answer: standin.Same(http.StatusOK, large)}

	sealed, _, err := clientOf(t, key, transport).DefaultAPI.GetSealedCopy(context.Background(), exampleID).Execute()

	if err != nil {
		t.Fatalf("a large sealed copy was refused: %v", err)
	}
	if sealed.SizeBytes != size {
		t.Errorf("the size reads %d, not %d", sealed.SizeBytes, size)
	}
}

func TestAnAnswerThatCannotBeReadIsQuotedByNoError(t *testing.T) {
	timeless := with(t, exampleOf(t, documentOf(t), "getEnvelope"), func(members map[string]any) {
		members["created_at"] = "signature=example"
	})
	for name, answer := range map[string]struct{ kind, body string }{
		"a page":              {"text/html", "<html>signature=example</html>"},
		"no JSON":             {"application/json", "<html>signature=example</html>"},
		"nothing":             {"application/json", ""},
		"null":                {"application/json", "null"},
		"a member missing":    {"application/json", `{"signature":"example"}`},
		"a time it is none":   {"application/json", timeless},
		"text after the JSON": {"application/json", exampleOf(t, documentOf(t), "getEnvelope") + " signature=example"},
	} {
		transport := &standin.Transport{
			Answer: standin.Same(http.StatusOK, answer.body),
			Header: http.Header{"Content-Type": {answer.kind}},
		}

		_, _, err := read(t, clientOf(t, key, transport))

		var refused *xipsign.GenericOpenAPIError
		if !errors.As(err, &refused) || err.Error() != xipsign.ErrUnreadable.Error() || len(refused.Body()) > 0 {
			t.Errorf("%s answered %v", name, err)
		}
	}
}

func TestTheListAnEmptyIDAsksForIsNotReadAsAnEnvelope(t *testing.T) {
	// The API's router takes a trailing slash, so an empty id asks for /envelopes/, the list.
	transport := &standin.Transport{Answer: standin.Same(http.StatusOK, exampleOf(t, documentOf(t), "listEnvelopes"))}

	_, _, err := clientOf(t, key, transport).DefaultAPI.GetEnvelope(context.Background(), "").Execute()

	var refused *xipsign.GenericOpenAPIError
	if !errors.As(err, &refused) || err.Error() != xipsign.ErrUnreadable.Error() {
		t.Errorf("the list answered %v", err)
	}
	if got := transport.Requests()[0].URL.Path; got != "/envelopes/" {
		t.Errorf("an empty id asked for %s", got)
	}
}

func TestARedirectWithNoAddressItCanReadIsAnErrorThatQuotesNothing(t *testing.T) {
	for name, transport := range map[string]*standin.Transport{
		"no address": {Answer: standin.Same(http.StatusFound, "")},
		"an address it can't parse": {
			Answer: standin.Same(http.StatusFound, ""),
			Header: http.Header{"Location": {"https://files.example.com/%zz?signature=example"}},
		},
	} {
		_, _, err := read(t, clientOf(t, key, transport))

		if !errors.Is(err, xipsign.ErrUnreadable) || strings.Contains(err.Error(), "signature") || strings.Contains(err.Error(), "%zz") {
			t.Errorf("%s answered %v", name, err)
		}
	}
}

// sentBy answers the body of the one request a call sends, answered with the operation's example.
func sentBy(t *testing.T, operation string, status int, made func(client *xipsign.APIClient) error) string {
	t.Helper()
	transport := &standin.Transport{Answer: standin.Same(status, exampleOf(t, documentOf(t), operation))}
	if err := made(clientOf(t, key, transport)); err != nil {
		t.Fatalf("%s answered %v", operation, err)
	}
	return string(transport.Requests()[0].Body)
}

// printsNone fails where any print of a value shows the credential, as text or as its bytes.
func printsNone(t *testing.T, credential string, values ...any) {
	t.Helper()
	inBytes := strings.Trim(fmt.Sprint([]byte(credential)), "[]")
	for _, value := range values {
		for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q"} {
			printed := fmt.Sprintf(format, value)
			if strings.Contains(printed, credential) || strings.Contains(printed, inBytes) {
				t.Errorf("%s of a %T shows the credential", format, value)
			}
		}
	}
}

// loggedAsJSON answers what slog's JSON handler writes of a value.
func loggedAsJSON(value any) string {
	var logged bytes.Buffer
	slog.New(slog.NewJSONHandler(&logged, nil)).Info("read", "value", value)
	return logged.String()
}

func TestARefusalKeepsItsRetryAfterOnItsResponse(t *testing.T) {
	for status, code := range map[int]string{
		http.StatusTooManyRequests:    "rate_limit_exceeded",
		http.StatusServiceUnavailable: "service_unavailable",
	} {
		refusal := `{"error":{"code":"` + code + `","message":"stand-in","request_id":"` + exampleID + `"}}`
		transport := &standin.Transport{Answer: standin.Same(status, refusal), Header: http.Header{"Retry-After": {"30"}}}

		_, response, err := read(t, clientOf(t, key, transport))

		var refused *xipsign.GenericOpenAPIError
		if !errors.As(err, &refused) || response == nil {
			t.Fatalf("a %d answered %v and %v", status, response, err)
		}
		if got := response.Header.Get("Retry-After"); response.StatusCode != status || got != "30" {
			t.Errorf("the response is %d with Retry-After %q", response.StatusCode, got)
		}
		if apiErr, ok := refused.Model().(xipsign.APIError); !ok || apiErr.Error.Code != code {
			t.Errorf("the model of a %d is %v", status, refused.Model())
		}
	}
}

func TestANullForAMemberThatCantBeOneIsRefused(t *testing.T) {
	document := documentOf(t)
	for _, member := range []string{"recipient_status", "envelope_status", "signed_at"} {
		nulled := with(t, exampleOf(t, document, "signSigningRequest"), func(members map[string]any) {
			members[member] = nil
		})
		transport := &standin.Transport{Answer: standin.Same(http.StatusOK, nulled)}
		body := xipsign.NewSignSigningRequest()
		body.SetInstruction("Sign the closing agreement.")

		_, _, err := clientOf(t, token, transport).DefaultAPI.SignSigningRequest(context.Background(), exampleID).
			IdempotencyKey("sign-3").SignSigningRequest(*body).Execute()

		if err == nil {
			t.Errorf("a null %s was taken", member)
		}
	}
}

func TestASigningRequestsFieldReadsWhenItShowsItsLabelItsFileAndItsSizeLimit(t *testing.T) {
	document := documentOf(t)
	const box = "01JF8Q4ZK3M7T2V9W5X1YH0RAM"
	digest := strings.Repeat("a", 64)
	changed := with(t, exampleOf(t, document, "getSigningRequest"), func(members map[string]any) {
		field := members["fields"].([]any)[0].(map[string]any)
		field["kind"] = "attachment"
		field["shown_when"] = map[string]any{"field_id": box, "checked": true}
		field["label"] = "Proof of insurance"
		field["attached"] = map[string]any{"sha256": digest, "name": "Proof of insurance.pdf", "pages": 2}
		field["max_bytes"] = 1048576
	})
	transport := &standin.Transport{Answer: standin.Same(http.StatusOK, changed)}

	request, _, err := clientOf(t, token, transport).DefaultAPI.GetSigningRequest(context.Background(), exampleID).Execute()

	if err != nil {
		t.Fatal(err)
	}
	field := request.Fields[0]
	if shown := field.ShownWhen.Get(); shown == nil || shown.FieldID != box || !shown.Checked {
		t.Errorf("shown_when reads %+v", shown)
	}
	if field.GetLabel() != "Proof of insurance" || field.GetMaxBytes() != 1048576 {
		t.Errorf("the field reads %q and %d", field.GetLabel(), field.GetMaxBytes())
	}
	attached := field.Attached.Get()
	if attached == nil || attached.SHA256 != digest || attached.Name != "Proof of insurance.pdf" || attached.Pages != 2 {
		t.Errorf("attached reads %+v", attached)
	}
}

func TestARecipientIsSentAsASignerUnlessGivenAnotherRole(t *testing.T) {
	signer := *xipsign.NewCreateEnvelopeRecipientsInner("Alex Kim", "alex.kim@example.com")
	unset := *xipsign.NewCreateEnvelopeRecipientsInner("Jordan Reyes", "jordan.reyes@example.com")
	copied := *xipsign.NewCreateEnvelopeRecipientsInner("Jordan Reyes", "jordan.reyes@example.com")
	copied.SetRole("copy")
	approver := *xipsign.NewCreateEnvelopeRecipientsInner("Riley Chen", "riley.chen@example.com")
	approver.SetRole("approver")
	for name, c := range map[string]struct {
		recipient xipsign.CreateEnvelopeRecipientsInner
		role      string
	}{"unset": {unset, "signer"}, "set": {copied, "copy"}, "approving": {approver, "approver"}} {
		body := bodyOf[xipsign.CreateEnvelope](t, requestExampleOf(t, documentOf(t), "createEnvelope"))
		// A signer stays first, whom the example's signature field names.
		body.SetRecipients([]xipsign.CreateEnvelopeRecipientsInner{signer, c.recipient})
		got := sentBy(t, "createEnvelope", http.StatusCreated, func(client *xipsign.APIClient) error {
			_, _, err := client.DefaultAPI.CreateEnvelope(context.Background()).
				IdempotencyKey("role-" + name).CreateEnvelope(body).Execute()
			return err
		})
		var sent struct {
			Recipients []struct {
				Role string `json:"role"`
			} `json:"recipients"`
		}
		if err := json.Unmarshal([]byte(got), &sent); err != nil || len(sent.Recipients) != 2 || sent.Recipients[1].Role != c.role {
			t.Errorf("%s sends %s", name, got)
		}
	}
}

func TestTheAddressesAnAnswerHoldsPrintAsAStar(t *testing.T) {
	document := documentOf(t)
	answering := func(operation string, status int) *xipsign.DefaultAPIService {
		return clientOf(t, key, &standin.Transport{Answer: standin.Same(status, exampleOf(t, document, operation))}).DefaultAPI
	}
	ctx := context.Background()
	sealed, _, err := answering("getSealedCopy", http.StatusOK).GetSealedCopy(ctx, exampleID).Execute()
	if err != nil {
		t.Fatal(err)
	}
	session, _, err := answering("createSigningSession", http.StatusCreated).CreateSigningSession(ctx, exampleID).
		IdempotencyKey("session-1").
		CreateSigningSession(bodyOf[xipsign.CreateSigningSession](t, requestExampleOf(t, document, "createSigningSession"))).
		Execute()
	if err != nil {
		t.Fatal(err)
	}
	draft, _, err := answering("createDraft", http.StatusCreated).CreateDraft(ctx).
		IdempotencyKey("draft-1").
		CreateDraft(bodyOf[xipsign.CreateDraft](t, requestExampleOf(t, document, "createDraft"))).
		Execute()
	if err != nil {
		t.Fatal(err)
	}
	waiting, response, err := answering("getSigningRequest", http.StatusOK).GetSigningRequest(ctx, exampleID).Execute()
	if err != nil {
		t.Fatal(err)
	}
	link := waiting.Documents[0].Link
	printsNone(t, link.URL, response, response.Body)

	for _, c := range []struct {
		address string
		values  []any
	}{
		{sealed.URL, []any{sealed, *sealed, []xipsign.SealedCopyDownload{*sealed}}},
		{session.GetEmbedURL(), []any{session, *session, []xipsign.SigningSession{*session}}},
		{draft.GetPrepareURL(), []any{draft, *draft, []xipsign.DraftCreated{*draft}}},
		{link.URL, []any{link, &link, waiting.Documents, waiting, *waiting}},
	} {
		if c.address == link.URL {
			for _, value := range []any{waiting, *waiting, waiting.Documents[0]} {
				if logged := loggedAsJSON(value); strings.Contains(logged, c.address) || !strings.Contains(logged, "URL:*") {
					t.Errorf("a %T is logged as %s", value, logged)
				}
			}
		}
		for _, value := range c.values {
			for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
				printed := fmt.Sprintf(format, value)
				if c.address == "" || strings.Contains(printed, c.address) || !strings.Contains(printed, "URL:*") {
					t.Errorf("%s of a %T printed as %s", format, value, printed)
				}
			}
		}
		// The first two, a value and its pointer or copy, logged each by itself.
		for _, value := range c.values[:2] {
			if logged := loggedAsJSON(value); strings.Contains(logged, c.address) || !strings.Contains(logged, "URL:*") {
				t.Errorf("a %T is logged as %s", value, logged)
			}
		}
	}
}

func TestAnAnswerWithNoAddressPrintsItAsNull(t *testing.T) {
	document := documentOf(t)
	ended := with(t, exampleOf(t, document, "createSigningSession"), func(members map[string]any) {
		members["embed_url"] = nil
	})
	transport := &standin.Transport{Answer: standin.Same(http.StatusCreated, ended)}

	session, _, err := clientOf(t, key, transport).DefaultAPI.CreateSigningSession(context.Background(), exampleID).
		IdempotencyKey("session-1").
		CreateSigningSession(bodyOf[xipsign.CreateSigningSession](t, requestExampleOf(t, document, "createSigningSession"))).
		Execute()

	if err != nil {
		t.Fatal(err)
	}
	if printed := fmt.Sprint(*session); !strings.Contains(printed, "EmbedURL:null") {
		t.Errorf("a session with no embed_url printed as %s", printed)
	}
}

func TestAFirstPageReadsWithNoPreviousCursor(t *testing.T) {
	first := with(t, exampleOf(t, documentOf(t), "listEnvelopes"), func(members map[string]any) {
		members["previous_cursor"] = nil
	})
	transport := &standin.Transport{Answer: standin.Same(http.StatusOK, first)}

	page, _, err := clientOf(t, key, transport).DefaultAPI.ListEnvelopes(context.Background()).Execute()

	if err != nil {
		t.Fatalf("a first page was refused: %v", err)
	}
	if len(page.Data) == 0 {
		t.Errorf("the first page reads no envelopes")
	}
	if page.PreviousCursor.Get() != nil {
		t.Errorf("a null previous_cursor reads %q", *page.PreviousCursor.Get())
	}
}

func TestAReplayedDraftReadsWithNoPrepareURL(t *testing.T) {
	document := documentOf(t)
	replayed := with(t, exampleOf(t, document, "createDraft"), func(members map[string]any) {
		members["prepare_url"] = nil
	})
	transport := &standin.Transport{Answer: standin.Same(http.StatusCreated, replayed)}

	draft, _, err := clientOf(t, key, transport).DefaultAPI.CreateDraft(context.Background()).
		IdempotencyKey("draft-1").
		CreateDraft(bodyOf[xipsign.CreateDraft](t, requestExampleOf(t, document, "createDraft"))).
		Execute()

	if err != nil {
		t.Fatalf("a replayed draft was refused: %v", err)
	}
	if draft.ID == "" {
		t.Errorf("the replayed draft reads no id")
	}
	if draft.PrepareURL.Get() != nil {
		t.Errorf("a null prepare_url reads as an address")
	}
}

func TestAConnectedAppsAccessTokenIsGuardedAsAKeyIs(t *testing.T) {
	transport := &standin.Transport{Answer: standin.Same(http.StatusOK, exampleOf(t, documentOf(t), "getConnection"))}
	client := clientOf(t, token, transport)

	connection, response, err := client.DefaultAPI.GetConnection(context.Background()).Execute()

	if err != nil {
		t.Fatal(err)
	}
	if connection.Organization.Name != "Larkmoor Title" {
		t.Errorf("the connection reads %+v", connection.Organization)
	}
	if got := response.Request.Header.Values("Authorization"); len(got) > 0 {
		t.Errorf("the request on the response carries Authorization")
	}
	elsewhere, err := client.GetConfig().HTTPClient.Get("https://files.example.com/sealed")
	if err != nil {
		t.Fatal(err)
	}
	elsewhere.Body.Close()
	requests := transport.Requests()
	if len(requests) != 2 {
		t.Fatalf("%d requests were sent, not 2", len(requests))
	}
	if got := requests[0].Header.Values("Authorization"); !reflect.DeepEqual(got, []string{"Bearer " + token}) {
		t.Errorf("Authorization to the API is %q", got)
	}
	if got := requests[1].Header.Values("Authorization"); len(got) > 0 {
		t.Errorf("a request elsewhere carries Authorization")
	}
	refusal := `{"error":{"code":"unauthorized","message":"stand-in","request_id":"` + exampleID + `"}}`
	_, _, refused := clientOf(t, token, &standin.Transport{Answer: standin.Same(http.StatusUnauthorized, refusal)}).
		DefaultAPI.GetConnection(context.Background()).Execute()
	unanswering := &http.Client{Transport: funcTransport(refuse)}
	unmade, err := xipsign.New(token, xipsign.WithHTTPClient(unanswering))
	if err != nil {
		t.Fatal(err)
	}
	_, _, unanswered := unmade.DefaultAPI.GetConnection(context.Background()).Execute()
	for _, failure := range []error{refused, unanswered} {
		if failure == nil {
			t.Fatal("a call that failed answered no error")
		}
		printsNone(t, token, failure)
	}
	config := client.GetConfig()
	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		for _, value := range []any{client, *client, config, *config, config.HTTPClient, *config.HTTPClient, config.HTTPClient.Transport} {
			if printed := fmt.Sprintf(format, value); strings.Contains(printed, token) {
				t.Errorf("%s of a %T shows the token", format, value)
			}
		}
	}
}

func TestAWebhooksSigningSecretPrintsAsAStar(t *testing.T) {
	document := documentOf(t)
	create := func(answer string) *xipsign.WebhookCreated {
		t.Helper()
		transport := &standin.Transport{Answer: standin.Same(http.StatusCreated, answer)}
		webhook, response, err := clientOf(t, token, transport).DefaultAPI.CreateWebhook(context.Background()).
			IdempotencyKey("webhook-1").
			CreateWebhook(bodyOf[xipsign.CreateWebhook](t, requestExampleOf(t, document, "createWebhook"))).
			Execute()
		if err != nil {
			t.Fatal(err)
		}
		if secret := webhook.GetSecret(); secret != "" {
			printsNone(t, secret, response, response.Body)
		}
		return webhook
	}

	webhook := create(exampleOf(t, document, "createWebhook"))

	secret := webhook.GetSecret()
	for _, value := range []any{webhook, *webhook, []xipsign.WebhookCreated{*webhook}} {
		for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
			printed := fmt.Sprintf(format, value)
			if secret == "" || strings.Contains(printed, secret) || !strings.Contains(printed, "Secret:*") {
				t.Errorf("%s of a %T printed as %s", format, value, printed)
			}
		}
	}
	for _, value := range []any{webhook, *webhook} {
		if logged := loggedAsJSON(value); strings.Contains(logged, secret) || !strings.Contains(logged, "Secret:*") {
			t.Errorf("a %T is logged as %s", value, logged)
		}
	}
	// An event type added later is read as it came.
	later := create(with(t, exampleOf(t, document, "createWebhook"), func(members map[string]any) {
		members["events"] = []any{"envelope.added_later"}
	}))
	if !reflect.DeepEqual(later.Events, []string{"envelope.added_later"}) {
		t.Errorf("the events read %v", later.Events)
	}
	replayed := create(with(t, exampleOf(t, document, "createWebhook"), func(members map[string]any) {
		members["secret"] = nil
	}))
	if printed := fmt.Sprint(*replayed); !strings.Contains(printed, "Secret:null") {
		t.Errorf("a webhook with no secret printed as %s", printed)
	}
}

func TestRemovingAWebhookGoesThroughWithA204Alone(t *testing.T) {
	remove := func(transport *standin.Transport) (*http.Response, error) {
		return clientOf(t, token, transport).DefaultAPI.DeleteWebhook(context.Background(), exampleID).Execute()
	}
	removed := &standin.Transport{Answer: standin.Same(http.StatusNoContent, "")}

	response, err := remove(removed)

	if err != nil || response == nil || response.StatusCode != http.StatusNoContent {
		t.Fatalf("a 204 answered %v and %v", response, err)
	}
	if request := removed.Requests()[0]; request.Method != http.MethodDelete || request.URL.Path != "/webhooks/"+exampleID {
		t.Errorf("the removal was %s %s", request.Method, request.URL.Path)
	}

	// Any other answer of success, such as a gateway's page, isn't the API's.
	for name, answer := range map[string]struct{ kind, body string }{
		"a page":    {"text/html", "<html>signature=example</html>"},
		"nothing":   {"application/json", ""},
		"an object": {"application/json", "{}"},
	} {
		_, err := remove(&standin.Transport{
			Answer: standin.Same(http.StatusOK, answer.body),
			Header: http.Header{"Content-Type": {answer.kind}},
		})

		var refused *xipsign.GenericOpenAPIError
		if !errors.As(err, &refused) || err.Error() != xipsign.ErrUnreadable.Error() || len(refused.Body()) > 0 {
			t.Errorf("a 200 with %s answered %v", name, err)
		}
	}

	refusal := `{"error":{"code":"not_found","message":"stand-in","request_id":"` + exampleID + `"}}`
	_, err = remove(&standin.Transport{Answer: standin.Same(http.StatusNotFound, refusal)})

	var refused *xipsign.GenericOpenAPIError
	if !errors.As(err, &refused) {
		t.Fatalf("a refused removal answered %v", err)
	}
	if apiErr, ok := refused.Model().(xipsign.APIError); !ok || apiErr.Error.Code != "not_found" {
		t.Errorf("the refusal's model is %v", refused.Model())
	}
}

func TestASignerWhoSignsInPersonIsSentWithAHost(t *testing.T) {
	const host = "casey.morgan@example.com"
	document := documentOf(t)

	recipient := *xipsign.NewCreateEnvelopeRecipientsInner("Jordan Reyes", "jordan.reyes@example.com")
	recipient.SetHostEmail(host)
	envelope := bodyOf[xipsign.CreateEnvelope](t, requestExampleOf(t, document, "createEnvelope"))
	envelope.SetRecipients([]xipsign.CreateEnvelopeRecipientsInner{recipient})
	direct := sentBy(t, "createEnvelope", http.StatusCreated, func(client *xipsign.APIClient) error {
		_, _, err := client.DefaultAPI.CreateEnvelope(context.Background()).
			IdempotencyKey("host-1").CreateEnvelope(envelope).Execute()
		return err
	})

	templated := *xipsign.NewCreateEnvelopeFromTemplateRecipientsInner("Jordan Reyes", "jordan.reyes@example.com")
	templated.SetHostEmail(host)
	fromTemplate := bodyOf[xipsign.CreateEnvelopeFromTemplate](t, requestExampleOf(t, document, "createEnvelopeFromTemplate"))
	fromTemplate.SetRecipients([]xipsign.CreateEnvelopeFromTemplateRecipientsInner{templated})
	viaTemplate := sentBy(t, "createEnvelopeFromTemplate", http.StatusCreated, func(client *xipsign.APIClient) error {
		_, _, err := client.DefaultAPI.CreateEnvelopeFromTemplate(context.Background(), exampleID).
			IdempotencyKey("host-2").CreateEnvelopeFromTemplate(fromTemplate).Execute()
		return err
	})

	for name, sent := range map[string]string{"createEnvelope": direct, "createEnvelopeFromTemplate": viaTemplate} {
		if !strings.Contains(sent, `"host_email":"`+host+`"`) {
			t.Errorf("%s sends %s", name, sent)
		}
	}
}

func TestAnEnvelopeReadsAnApproverAHandOffAndAnInPersonSignersHost(t *testing.T) {
	const host, next = "casey.morgan@example.com", "01JF8Q4ZK3M7T2V9W5X1YH0RAM"
	at := time.Date(2026, 12, 10, 21, 12, 4, 0, time.UTC)
	document := documentOf(t)
	changed := with(t, exampleOf(t, document, "getEnvelope"), func(members map[string]any) {
		signer := members["recipients"].([]any)[0].(map[string]any)
		approver := maps.Clone(signer)
		approver["role"], approver["status"], approver["signed_at"] = "approver", "approved", nil
		approver["approved_at"] = "2026-12-10T21:12:04.000Z"
		handed := maps.Clone(signer)
		handed["status"], handed["signed_at"] = "handed_off", nil
		handed["handed_off_at"], handed["handed_off_to"] = "2026-12-10T21:12:04.000Z", next
		hosted := maps.Clone(signer)
		hosted["host_email"] = host
		members["recipients"] = []any{approver, handed, hosted}
	})
	transport := &standin.Transport{Answer: standin.Same(http.StatusOK, changed)}

	envelope, _, err := read(t, clientOf(t, key, transport))

	if err != nil {
		t.Fatal(err)
	}
	approver, handed, hosted := envelope.Recipients[0], envelope.Recipients[1], envelope.Recipients[2]
	if approved := approver.ApprovedAt.Get(); approver.Role != "approver" || approver.Status != "approved" || approved == nil || !approved.Equal(at) {
		t.Errorf("the approver reads %+v", approver)
	}
	if handedAt := handed.HandedOffAt.Get(); handed.Status != "handed_off" || handedAt == nil || !handedAt.Equal(at) || handed.GetHandedOffTo() != next {
		t.Errorf("the hand-off reads %+v", handed)
	}
	if hosted.GetHostEmail() != host || approver.HostEmail.Get() != nil || approver.HandedOffTo.Get() != nil {
		t.Errorf("the host reads %q, and the approver's %q", hosted.GetHostEmail(), approver.GetHostEmail())
	}

	created := with(t, exampleOf(t, document, "createEnvelope"), func(members map[string]any) {
		recipient := members["recipients"].([]any)[0].(map[string]any)
		recipient["role"], recipient["host_email"] = "approver", host
	})
	sent := &standin.Transport{Answer: standin.Same(http.StatusCreated, created)}
	made, _, err := clientOf(t, key, sent).DefaultAPI.CreateEnvelope(context.Background()).
		IdempotencyKey("approver-1").
		CreateEnvelope(bodyOf[xipsign.CreateEnvelope](t, requestExampleOf(t, document, "createEnvelope"))).
		Execute()

	if err != nil {
		t.Fatal(err)
	}
	if first := made.Recipients[0]; first.Role != "approver" || first.GetHostEmail() != host {
		t.Errorf("the envelope made reads %+v", first)
	}
}

func TestAnAnswerIsReadWithARoleAStatusAFieldKindAndAnErrorCodeAddedLater(t *testing.T) {
	document := documentOf(t)
	later := with(t, exampleOf(t, document, "getEnvelope"), func(members map[string]any) {
		recipient := members["recipients"].([]any)[0].(map[string]any)
		recipient["role"], recipient["status"], recipient["nickname"] = "witness", "sealed", "added later"
	})
	envelope, _, err := read(t, clientOf(t, key, &standin.Transport{Answer: standin.Same(http.StatusOK, later)}))
	if err != nil {
		t.Fatal(err)
	}
	if first := envelope.Recipients[0]; first.Role != "witness" || first.Status != "sealed" || first.AdditionalProperties["nickname"] != "added later" {
		t.Errorf("the recipient reads %+v", first)
	}

	stamped := with(t, exampleOf(t, document, "getSigningRequest"), func(members map[string]any) {
		members["fields"].([]any)[0].(map[string]any)["kind"] = "stamp"
	})
	signing := &standin.Transport{Answer: standin.Same(http.StatusOK, stamped)}
	request, _, err := clientOf(t, token, signing).DefaultAPI.GetSigningRequest(context.Background(), exampleID).Execute()
	if err != nil {
		t.Fatal(err)
	}
	if got := request.Fields[0].Kind; got != "stamp" {
		t.Errorf("the field's kind reads %q", got)
	}

	instructed := xipsign.NewSignSigningRequest()
	instructed.SetInstruction("Sign the closing agreement.")
	// The four codes this version of the document adds, and one added after it.
	for _, code := range []string{
		"signing_limit_required", "already_approved", "already_handed_off", "hand_over_required", "a_code_added_later",
	} {
		refusal := `{"error":{"code":"` + code + `","message":"stand-in","request_id":"` + exampleID + `"}}`
		transport := &standin.Transport{Answer: standin.Same(http.StatusConflict, refusal)}

		_, _, err := clientOf(t, token, transport).DefaultAPI.SignSigningRequest(context.Background(), exampleID).
			IdempotencyKey("sign-1").SignSigningRequest(*instructed).Execute()

		var refused *xipsign.GenericOpenAPIError
		if !errors.As(err, &refused) {
			t.Fatalf("%s: the error is %v", code, err)
		}
		if apiErr, ok := refused.Model().(xipsign.APIError); !ok || apiErr.Error.Code != code {
			t.Errorf("%s: the refusal's model is %v", code, refused.Model())
		}
	}
}

func TestAFilledValueIsHeldToItsKindsOwnAndOneOfAKindAddedLaterIsHandedOnAsItCame(t *testing.T) {
	// The document gives a filled value as one of five kinds, each with members of its own, and the
	// SDK as one type whose kind says which it is.
	document := documentOf(t)
	filledWith := func(value map[string]any) (xipsign.SigningRequestFilledInnerValue, error) {
		t.Helper()
		answer := with(t, exampleOf(t, document, "getSigningRequest"), func(members map[string]any) {
			members["filled"].([]any)[0].(map[string]any)["value"] = value
		})
		transport := &standin.Transport{Answer: standin.Same(http.StatusOK, answer)}
		request, _, err := clientOf(t, token, transport).DefaultAPI.GetSigningRequest(context.Background(), exampleID).Execute()
		if err != nil {
			return xipsign.SigningRequestFilledInnerValue{}, err
		}
		return request.Filled[0].Value, nil
	}
	mark := strings.Repeat("c", 64)

	for _, c := range []struct {
		value map[string]any
		read  func(got xipsign.SigningRequestFilledInnerValue) bool
	}{
		{
			map[string]any{"kind": "text", "text": "$250,000"},
			func(got xipsign.SigningRequestFilledInnerValue) bool { return got.GetText() == "$250,000" },
		},
		{
			map[string]any{"kind": "day", "day": "2026-12-10"},
			func(got xipsign.SigningRequestFilledInnerValue) bool { return got.GetDay() == "2026-12-10" },
		},
		{
			map[string]any{"kind": "checkbox", "checked": true},
			func(got xipsign.SigningRequestFilledInnerValue) bool { return got.GetChecked() },
		},
		{
			map[string]any{"kind": "file", "name": "Proof of insurance.pdf"},
			func(got xipsign.SigningRequestFilledInnerValue) bool {
				return got.GetName() == "Proof of insurance.pdf"
			},
		},
		{
			map[string]any{"kind": "mark", "mark_sha256": mark, "signer": map[string]any{"name": "Riley Chen"}},
			func(got xipsign.SigningRequestFilledInnerValue) bool {
				return got.GetMarkSHA256() == mark && got.Signer != nil && got.Signer.Name == "Riley Chen"
			},
		},
		{
			// A member a text doesn't have, such as one added to it later, is kept beside its own.
			map[string]any{"kind": "text", "text": "$250,000", "day": float64(5)},
			func(got xipsign.SigningRequestFilledInnerValue) bool {
				return got.GetText() == "$250,000" && got.Day == nil && got.AdditionalProperties["day"] == float64(5)
			},
		},
	} {
		got, err := filledWith(c.value)
		if err != nil || got.Kind != c.value["kind"] || !c.read(got) {
			t.Errorf("%v reads %+v and %v", c.value, got, err)
		}
	}

	for _, value := range []map[string]any{
		{"kind": "note", "text": "a member a text has too"},
		{
			"kind": "drawing", "text": map[string]any{"lines": float64(2)}, "day": float64(5), "checked": "yes",
			"name": []any{"a"}, "signer": map[string]any{"email": "casey.morgan@example.com"}, "shape": "added later",
		},
	} {
		got, err := filledWith(value)
		if err != nil {
			t.Fatalf("%v, of a kind added later, answered %v", value, err)
		}
		own := maps.Clone(value)
		delete(own, "kind")
		if got.Kind != value["kind"] || !reflect.DeepEqual(got.AdditionalProperties, own) {
			t.Errorf("%v reads %+v", value, got)
		}
		if got.Text != nil || got.Day != nil || got.Checked != nil || got.Name != nil || got.MarkSHA256 != nil || got.Signer != nil {
			t.Errorf("%v reads as one of the five: %+v", value, got)
		}
		written, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		var back map[string]any
		if err := json.Unmarshal(written, &back); err != nil || !reflect.DeepEqual(back, value) {
			t.Errorf("%v is written again as %s", value, written)
		}
	}

	for name, value := range map[string]map[string]any{
		"a text with only a day":   {"kind": "text", "day": "2026-12-10"},
		"a text that is a number":  {"kind": "text", "text": 5},
		"a day with only a text":   {"kind": "day", "text": "2026-12-10"},
		"a tick that is a text":    {"kind": "checkbox", "checked": "yes"},
		"a file with a null name":  {"kind": "file", "name": nil},
		"a mark with no signer":    {"kind": "mark", "mark_sha256": mark},
		"a signer with no name":    {"kind": "mark", "mark_sha256": mark, "signer": map[string]any{}},
		"no kind":                  {"text": "$250,000"},
		"a kind that is no string": {"kind": 5},
	} {
		if got, err := filledWith(value); err == nil || err.Error() != xipsign.ErrUnreadable.Error() {
			t.Errorf("%s reads %+v and %v", name, got, err)
		}
	}
}
