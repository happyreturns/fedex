package api

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/happyreturns/fedex/models"
	"github.com/sirupsen/logrus"
)

// Sentinel credential values and PII, unique enough that a substring match in
// the logged output can only mean a leak.
const (
	sentinelKey      = "SENTINEL-KEY-4f1a"
	sentinelPassword = "SENTINEL-PASSWORD-9c2b"
	sentinelAccount  = "SENTINEL-ACCOUNT-7d3e"
	sentinelMeter    = "SENTINEL-METER-1e8f"

	sentinelPerson  = "SENTINEL-PERSON-NAME"
	sentinelCompany = "SENTINEL-COMPANY-NAME"
	sentinelEmail   = "sentinel-pii@example.com"
	sentinelPhone   = "5559990000"
	sentinelStreet1 = "SENTINEL-STREET-ONE"
	sentinelStreet2 = "SENTINEL-STREET-TWO"
)

var allSentinels = []string{
	sentinelKey, sentinelPassword, sentinelAccount, sentinelMeter,
	sentinelPerson, sentinelCompany, sentinelEmail, sentinelPhone,
	sentinelStreet1, sentinelStreet2,
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func respond(body string) roundTripFunc {
	return func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
		}, nil
	}
}

// captureLogs swaps the package logger for one writing JSON to a buffer, and
// restores it when the test ends.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf := &bytes.Buffer{}
	l := logrus.New()
	l.SetOutput(buf)
	l.SetFormatter(&logrus.JSONFormatter{})

	orig := logger
	logger = logrus.NewEntry(l).WithField("app", "fedex")
	t.Cleanup(func() { logger = orig })
	return buf
}

func testAPIWithClient(rt http.RoundTripper) API {
	return API{
		Key:        sentinelKey,
		Password:   sentinelPassword,
		Account:    sentinelAccount,
		Meter:      sentinelMeter,
		FedExURL:   "http://fedex.invalid",
		HttpClient: &http.Client{Transport: rt},
	}
}

// piiPickup returns a pickup whose contact and addresses are all sentinels.
func piiPickup() *models.Pickup {
	return &models.Pickup{
		PickupLocation: models.PickupLocation{
			Contact: models.Contact{
				PersonName:   sentinelPerson,
				CompanyName:  sentinelCompany,
				PhoneNumber:  sentinelPhone,
				EmailAddress: sentinelEmail,
			},
			Address: models.Address{
				StreetLines:         []string{sentinelStreet1, sentinelStreet2},
				City:                "Santa Monica",
				StateOrProvinceCode: "CA",
				PostalCode:          "90404",
				CountryCode:         "US",
			},
		},
		ToAddress: models.Address{
			StreetLines: []string{sentinelStreet1},
			CountryCode: "CA",
		},
	}
}

func piiRequest(t *testing.T, a API) *models.Envelope {
	t.Helper()
	window := &models.PickupTimeWindow{
		ReadyTime: time.Date(2024, 1, 2, 9, 0, 0, 0, time.UTC),
		CloseTime: time.Date(2024, 1, 2, 17, 0, 0, 0, time.UTC),
	}
	req, err := a.createPickupRequest(piiPickup(), window)
	if err != nil {
		t.Fatalf("createPickupRequest: %s", err)
	}
	return req
}

func assertNoSecrets(t *testing.T, logged string) {
	t.Helper()
	for _, s := range allSentinels {
		if strings.Contains(logged, s) {
			t.Errorf("logged output leaks %q:\n%s", s, logged)
		}
	}
}

// assertLogged checks that the expected error log entry was emitted, and that
// it still carries a (redacted) request so the log stays useful.
func assertLogged(t *testing.T, logged, msg string) {
	t.Helper()
	if !strings.Contains(logged, `"msg":"`+msg+`"`) {
		t.Fatalf("expected %q log entry, got: %s", msg, logged)
	}
	if !strings.Contains(logged, "CreatePickupRequest") {
		t.Errorf("expected redacted request in log output, got: %s", logged)
	}
	if !strings.Contains(logged, models.Redacted) {
		t.Errorf("expected %q placeholder in log output, got: %s", models.Redacted, logged)
	}
}

// assertWireUnchanged checks the XML sent to FedEx is the full, unredacted
// request, and that the caller's envelope was not mutated.
func assertWireUnchanged(t *testing.T, sent string, req *models.Envelope, before []byte) {
	t.Helper()
	for _, s := range allSentinels {
		if !strings.Contains(sent, s) {
			t.Errorf("wire payload is missing %q; it must not be redacted", s)
		}
	}
	after, err := xml.Marshal(req)
	if err != nil {
		t.Fatalf("marshal after: %s", err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("original request was mutated:\nbefore: %s\nafter:  %s", before, after)
	}
	if sent != string(before) {
		t.Errorf("wire payload differs from marshalled original request")
	}
}

func TestMakeRequestLogsRedactedRequest_ErrorPostingXML(t *testing.T) {
	logs := captureLogs(t)
	var sent string
	a := testAPIWithClient(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		sent = string(b)
		return nil, errors.New("connection refused")
	}))
	req := piiRequest(t, a)
	before, _ := xml.Marshal(req)

	err := a.makeRequestAndUnmarshalResponse("/pickup/v17", req, &models.CreatePickupResponseEnvelope{})
	if err == nil {
		t.Fatal("expected error")
	}

	assertLogged(t, logs.String(), "error-posting-xml")
	assertNoSecrets(t, logs.String())
	assertWireUnchanged(t, sent, req, before)
}

func TestMakeRequestLogsRedactedRequest_ErrorParsingXML(t *testing.T) {
	logs := captureLogs(t)
	var sent string
	a := testAPIWithClient(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		sent = string(b)
		return respond("<<< this is not xml")(r)
	}))
	req := piiRequest(t, a)
	before, _ := xml.Marshal(req)

	err := a.makeRequestAndUnmarshalResponse("/pickup/v17", req, &models.CreatePickupResponseEnvelope{})
	if err == nil {
		t.Fatal("expected error")
	}

	assertLogged(t, logs.String(), "error-parsing-xml")
	assertNoSecrets(t, logs.String())
	assertWireUnchanged(t, sent, req, before)
}

func TestMakeRequestLogsRedactedRequest_ErrorResponse(t *testing.T) {
	logs := captureLogs(t)
	var sent string
	const errReply = `<SOAP-ENV:Envelope xmlns:SOAP-ENV="http://schemas.xmlsoap.org/soap/envelope/">
<SOAP-ENV:Body><CreatePickupReply>
<HighestSeverity>ERROR</HighestSeverity>
<Notifications><Severity>ERROR</Severity><Code>9999</Code><Message>Something went wrong</Message></Notifications>
</CreatePickupReply></SOAP-ENV:Body></SOAP-ENV:Envelope>`
	a := testAPIWithClient(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		sent = string(b)
		return respond(errReply)(r)
	}))
	req := piiRequest(t, a)
	before, _ := xml.Marshal(req)

	err := a.makeRequestAndUnmarshalResponse("/pickup/v17", req, &models.CreatePickupResponseEnvelope{})
	if err == nil || !strings.Contains(err.Error(), "Something went wrong") {
		t.Fatalf("expected response error, got %v", err)
	}

	assertLogged(t, logs.String(), "error-response")
	assertNoSecrets(t, logs.String())
	assertWireUnchanged(t, sent, req, before)
}

func TestMakeRequestSuccessPathLogsNothing(t *testing.T) {
	// Success path: nothing is logged and the request is still sent in full.
	logs := captureLogs(t)
	a := testAPIWithClient(respond(`<Envelope><Body><CreatePickupReply><HighestSeverity>SUCCESS</HighestSeverity></CreatePickupReply></Body></Envelope>`))
	req := piiRequest(t, a)
	if err := a.makeRequestAndUnmarshalResponse("/pickup/v17", req, &models.CreatePickupResponseEnvelope{}); err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	if logs.Len() != 0 {
		t.Errorf("expected no logs on success, got %s", logs.String())
	}
}
