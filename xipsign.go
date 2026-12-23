package xipsign

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"
)

// ErrNoAPIKey is what New answers when it is given no key a request can carry.
var ErrNoAPIKey = errors.New(messageAPIKeyMissing)

// ErrNotHTTPS is what New answers when the base URL is neither https nor http on localhost.
var ErrNotHTTPS = errors.New(messageNotHTTPS)

// An Option sets what New takes beside your API key.
type Option func(*Configuration)

// WithBaseURL names where the API answers: https://api.xipsign.com unless you name another. Your
// key is sent to that address alone, over https, or over http on localhost.
func WithBaseURL(baseURL string) Option {
	return func(cfg *Configuration) {
		cfg.Servers = ServerConfigurations{{URL: strings.TrimSuffix(baseURL, "/")}}
	}
}

// WithHTTPClient names the client each request is sent with. The SDK sends with a copy of it, which
// follows no redirect. Given none, it sends over https with a copy of http.DefaultClient, and over
// http on localhost with a client and a transport of its own, as New says.
func WithHTTPClient(httpClient *http.Client) Option {
	return func(cfg *Configuration) {
		cfg.HTTPClient = httpClient
	}
}

// New makes a client of XipSign's API from apiKey: your API key, made in the developer console, or
// the access token of an app a person connected to their organization, which the calls for
// connected apps take. Each request it sends to the API carries it as a bearer token and names
// APIVersion in its Xip-Version header. It isn't kept in the configuration, so that printing the
// client or what it holds shows none, and a redirect is answered rather than followed, so that it
// goes to the API alone. A key or token that is empty or only spaces, or that holds a character a
// header can't carry, is refused with ErrNoAPIKey.
//
// Over http on localhost, where the key goes in the clear, the client reads none of Go's defaults,
// which any code in your program can change. With no client given, or with http.DefaultClient, it
// sends with a client of its own; with a client whose Transport is nil or is http.DefaultTransport,
// it sends with a copy of that client whose transport is its own. That transport asks no proxy, and
// it looks a name up with a resolver of its own, not net.DefaultResolver.
func New(apiKey string, options ...Option) (*APIClient, error) {
	if !sendable(apiKey) {
		return nil, ErrNoAPIKey
	}
	cfg := NewConfiguration()
	cfg.AddDefaultHeader("Xip-Version", APIVersion)
	for _, option := range options {
		if option != nil {
			option(cfg)
		}
	}
	if len(cfg.Servers) == 0 {
		return nil, ErrNotHTTPS
	}
	base, err := url.Parse(cfg.Servers[0].URL)
	if err != nil {
		return nil, err
	}
	host := base.Hostname()
	local := host == "localhost" || net.ParseIP(host).IsLoopback()
	if base.Scheme != "https" && !(base.Scheme == "http" && local) {
		return nil, ErrNotHTTPS
	}
	cfg.HTTPClient = authorized(cfg.HTTPClient, base, apiKey)
	return NewAPIClient(cfg), nil
}

// sendable reports whether a header can carry apiKey: it holds more than spaces, and no control
// character but a tab.
func sendable(apiKey string) bool {
	if strings.TrimSpace(apiKey) == "" {
		return false
	}
	for i := 0; i < len(apiKey); i++ {
		if b := apiKey[i]; (b < ' ' && b != '\t') || b == 0x7f {
			return false
		}
	}
	return true
}

// authorized answers a copy of httpClient that sends the key with each request to base's scheme and
// host, and follows no redirect. Over http it reads neither http.DefaultClient nor
// http.DefaultTransport, and it sends through a transport of its own where the copy's Transport is
// nil or is one isDefaultTransport takes as http.DefaultTransport, as New says.
func authorized(httpClient *http.Client, base *url.URL, apiKey string) *http.Client {
	plain := base.Scheme == "http"
	if plain && httpClient == http.DefaultClient {
		httpClient = nil
	}
	var sending http.Client
	if httpClient != nil {
		sending = *httpClient
	} else if !plain {
		sending = *http.DefaultClient
	}
	next := sending.Transport
	if plain && (next == nil || isDefaultTransport(next)) {
		next = direct()
	} else if next == nil {
		next = http.DefaultTransport
	}
	sending.Transport = &bearer{
		scheme: base.Scheme,
		host:   base.Host,
		// A function, which fmt prints as an address, so that no print of the client shows the key.
		header: func() string { return "Bearer " + apiKey },
		next:   next,
	}
	sending.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &sending
}

// isDefaultTransport reports whether transport is http.DefaultTransport itself, comparing the two
// only where Go can compare the transport given, so that it never panics. A transport Go can't
// compare, as one made of a func, a map or a slice, or a struct that holds one, is taken as the
// global where its type is the global's.
func isDefaultTransport(transport http.RoundTripper) bool {
	global := http.DefaultTransport
	if transport == nil || global == nil || reflect.TypeOf(transport) != reflect.TypeOf(global) {
		return false
	}
	return !reflect.ValueOf(transport).Comparable() || transport == global
}

// direct answers a transport of the SDK's own, made for one client with an http base: it asks no
// proxy, and its dialer looks a name up with a resolver of its own, not net.DefaultResolver, which
// any code in the program can replace.
func direct() *http.Transport {
	dialer := &net.Dialer{Timeout: directDialTimeout, Resolver: &net.Resolver{}}
	return &http.Transport{
		Proxy:           nil,
		DialContext:     dialer.DialContext,
		IdleConnTimeout: directIdleTimeout,
	}
}

// bearer is the http.RoundTripper that adds the key to a request for the API.
type bearer struct {
	scheme, host string
	header       func() string
	next         http.RoundTripper
}

// RoundTrip sends a copy of request with the key where it goes to the API, and request as it is
// where it goes anywhere else.
func (b *bearer) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Scheme != b.scheme || request.URL.Host != b.host {
		return b.next.RoundTrip(request)
	}
	sent := request.Clone(request.Context())
	sent.Header.Set("Authorization", b.header())
	response, err := b.next.RoundTrip(sent)
	if response != nil {
		response.Request = request
	}
	// net/http parses a redirect's Location before it asks whether to follow it, and its error quotes
	// one it can't parse. No answer of the API is a redirect, so such an answer is unreadable here,
	// and its address goes unquoted.
	if response != nil && response.StatusCode >= 300 && response.StatusCode < 400 && response.StatusCode != http.StatusNotModified {
		location := response.Header.Get("Location")
		if _, unparsed := request.URL.Parse(location); location == "" || unparsed != nil {
			response.Body.Close()
			return nil, errUnreadable
		}
	}
	return response, err
}

// An address an answer holds is its own credential, which reads or opens what it names with no key,
// and so is a webhook's signing secret, which createWebhook answers once. A type that holds one
// prints it as *: by fmt wherever fmt calls String, which it does not under an unexported field of a
// struct of yours, and by slog where the value itself is what you log. json.Marshal keeps it, and so
// does slog's JSON handler where the value sits inside a slice, a map or a struct of yours.

// String prints the sealed copy's download with its address as *.
func (o SealedCopyDownload) String() string {
	return fmt.Sprintf("{SizeBytes:%d SHA256:%s SealedAt:%s URL:* ExpiresAt:%s}",
		o.SizeBytes, o.SHA256, o.SealedAt.Format(time.RFC3339Nano), o.ExpiresAt.Format(time.RFC3339Nano))
}

// GoString prints the download as String does, for %#v.
func (o SealedCopyDownload) GoString() string { return o.String() }

// LogValue logs the download as String prints it.
func (o SealedCopyDownload) LogValue() slog.Value { return slog.StringValue(o.String()) }

// String prints the signing session with its embed_url as *, or as null where it has none.
func (o SigningSession) String() string {
	return fmt.Sprintf("{ID:%s EnvelopeID:%s RecipientID:%s Origin:%s EmbedURL:%s ExpiresAt:%s}",
		o.ID, o.EnvelopeID, o.RecipientID, o.Origin, masked(o.EmbedURL), o.ExpiresAt.Format(time.RFC3339Nano))
}

// GoString prints the session as String does, for %#v.
func (o SigningSession) GoString() string { return o.String() }

// LogValue logs the session as String prints it.
func (o SigningSession) LogValue() slog.Value { return slog.StringValue(o.String()) }

// String prints the draft with its prepare_url as *, or as null where it has none.
func (o DraftCreated) String() string {
	return fmt.Sprintf("{ID:%s PrepareURL:%s ExpiresAt:%s}", o.ID, masked(o.PrepareURL), o.ExpiresAt.Format(time.RFC3339Nano))
}

// GoString prints the draft as String does, for %#v.
func (o DraftCreated) GoString() string { return o.String() }

// LogValue logs the draft as String prints it.
func (o DraftCreated) LogValue() slog.Value { return slog.StringValue(o.String()) }

// String prints the link to a signing request's document with its address as *.
func (o SigningRequestDocumentsInnerLink) String() string {
	return fmt.Sprintf("{URL:* ExpiresAt:%s}", o.ExpiresAt.Format(time.RFC3339Nano))
}

// GoString prints the link as String does, for %#v.
func (o SigningRequestDocumentsInnerLink) GoString() string { return o.String() }

// LogValue logs the link as String prints it.
func (o SigningRequestDocumentsInnerLink) LogValue() slog.Value { return slog.StringValue(o.String()) }

// String prints a new webhook with its signing secret as *, or as null where the answer holds none.
func (o WebhookCreated) String() string {
	return fmt.Sprintf("{ID:%s URL:%s Events:%v CreatedAt:%s Secret:%s}",
		o.ID, o.URL, o.Events, o.CreatedAt.Format(time.RFC3339Nano), masked(o.Secret))
}

// GoString prints the webhook as String does, for %#v.
func (o WebhookCreated) GoString() string { return o.String() }

// LogValue logs the webhook as String prints it.
func (o WebhookCreated) LogValue() slog.Value { return slog.StringValue(o.String()) }

// LogValue logs the signing request as %+v prints it, each document's address as *.
func (o SigningRequest) LogValue() slog.Value { return slog.StringValue(fmt.Sprintf("%+v", o)) }

// LogValue logs the document as %+v prints it, its address as *.
func (o SigningRequestDocumentsInner) LogValue() slog.Value {
	return slog.StringValue(fmt.Sprintf("%+v", o))
}

// masked answers * for a credential an answer holds, and null where it holds none.
func masked(credential NullableString) string {
	if credential.Get() == nil {
		return "null"
	}
	return "*"
}
