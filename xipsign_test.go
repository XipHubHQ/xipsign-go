package xipsign_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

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

func TestARecipientIsSentAsASignerUnlessSetToGetACopy(t *testing.T) {
	signer := *xipsign.NewCreateEnvelopeRecipientsInner("Jordan Reyes", "jordan.reyes@example.com")
	copied := *xipsign.NewCreateEnvelopeRecipientsInner("Jordan Reyes", "jordan.reyes@example.com")
	copied.SetRole("copy")
	for name, c := range map[string]struct {
		recipient xipsign.CreateEnvelopeRecipientsInner
		sent      string
	}{"unset": {signer, `"role":"signer"`}, "set": {copied, `"role":"copy"`}} {
		body := bodyOf[xipsign.CreateEnvelope](t, requestExampleOf(t, documentOf(t), "createEnvelope"))
		body.SetRecipients([]xipsign.CreateEnvelopeRecipientsInner{c.recipient})
		got := sentBy(t, "createEnvelope", http.StatusCreated, func(client *xipsign.APIClient) error {
			_, _, err := client.DefaultAPI.CreateEnvelope(context.Background()).
				IdempotencyKey("role-" + name).CreateEnvelope(body).Execute()
			return err
		})
		if !strings.Contains(got, c.sent) {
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

	for _, c := range []struct {
		address string
		values  []any
	}{
		{sealed.URL, []any{sealed, *sealed, []xipsign.SealedCopyDownload{*sealed}}},
		{session.GetEmbedURL(), []any{session, *session, []xipsign.SigningSession{*session}}},
		{draft.GetPrepareURL(), []any{draft, *draft, []xipsign.DraftCreated{*draft}}},
	} {
		for _, value := range c.values {
			for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
				printed := fmt.Sprintf(format, value)
				if c.address == "" || strings.Contains(printed, c.address) || !strings.Contains(printed, "URL:*") {
					t.Errorf("%s of a %T printed as %s", format, value, printed)
				}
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
