package api

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/happyreturns/fedex/models"
	"github.com/happyreturns/fedex/utils/redact"
	"github.com/sirupsen/logrus"
	logrusTest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	secretKey      = "sentinel-key-7f3a91"
	secretPassword = "sentinel-password-c41d08"
	secretAccount  = "sentinel-account-510087"
	secretMeter    = "sentinel-meter-118562"

	contactName   = "Sentinel Shipper Person"
	contactPhone  = "3105550142"
	contactEmail  = "sentinel.shipper@example.test"
	contactStreet = "742 Sentinel Terrace"
	notifyEmail   = "sentinel.notify@example.test"
)

var (
	credentialValues = []string{secretKey, secretPassword, secretAccount, secretMeter}
	contactValues    = []string{contactName, contactPhone, contactEmail, contactStreet, notifyEmail}
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// captureLogs swaps the package logger for one that records its entries.
func captureLogs(t *testing.T) *logrusTest.Hook {
	t.Helper()
	l := logrus.New()
	l.Out = io.Discard
	hook := logrusTest.NewLocal(l)

	original := logger
	logger = l.WithField("app", "fedex")
	t.Cleanup(func() { logger = original })
	return hook
}

func redactionTestEnvelope(t *testing.T, a API) *models.Envelope {
	t.Helper()
	envelope, err := a.processShipmentRequest(&models.Shipment{
		FromAndTo: models.FromAndTo{
			FromAddress: models.Address{
				StreetLines:         []string{contactStreet},
				City:                "Santa Monica",
				StateOrProvinceCode: "CA",
				PostalCode:          "90404",
				CountryCode:         "US",
			},
			FromContact: models.Contact{
				PersonName:   contactName,
				PhoneNumber:  contactPhone,
				EmailAddress: contactEmail,
			},
			ToContact: models.Contact{
				PersonName:  contactName,
				CompanyName: "FedEx",
				PhoneNumber: contactPhone,
			},
			ToAddress: models.Address{
				StreetLines:         []string{contactStreet},
				City:                "Santa Monica",
				StateOrProvinceCode: "CA",
				PostalCode:          "90404",
				CountryCode:         "US",
			},
		},
		NotificationEmail: notifyEmail,
		References:        []string{"reference"},
		Service:           "FEDEX_GROUND",
	})
	require.NoError(t, err)
	return envelope
}

// errorReply is a failed FedEx reply that echoes the credentials and contact
// details back, as a fault could.
func errorReply() string {
	return `<SOAP-ENV:Envelope xmlns:SOAP-ENV="http://schemas.xmlsoap.org/soap/envelope/"><SOAP-ENV:Body>` +
		`<ProcessShipmentReply xmlns="http://fedex.com/ws/ship/v26">` +
		`<HighestSeverity>ERROR</HighestSeverity>` +
		`<Notifications><Severity>ERROR</Severity><Source>ship</Source><Code>1000</Code>` +
		`<Message>Authentication failed for account ` + secretAccount + ` meter ` + secretMeter + `</Message></Notifications>` +
		`<Echo><Key>` + secretKey + `</Key><Password>` + secretPassword + `</Password>` +
		`<AccountNumber>` + secretAccount + `</AccountNumber><MeterNumber>` + secretMeter + `</MeterNumber>` +
		`<Contact><PersonName>` + contactName + `</PersonName><PhoneNumber>` + contactPhone + `</PhoneNumber>` +
		`<EMailAddress>` + contactEmail + `</EMailAddress></Contact>` +
		`<Address><StreetLines>` + contactStreet + `</StreetLines><City>Santa Monica</City></Address></Echo>` +
		`</ProcessShipmentReply></SOAP-ENV:Body></SOAP-ENV:Envelope>`
}

func TestMakeRequestErrorPathsLogRedactedRequest(t *testing.T) {
	tests := []struct {
		name        string
		wantMessage string
		// reply is what FedEx answers; empty means the HTTP call itself fails.
		reply        string
		wantResponse bool
	}{
		{
			name:        "post fails",
			wantMessage: "error-posting-xml",
		},
		{
			name:        "response is not xml",
			wantMessage: "error-parsing-xml",
			// Cut off in the middle of a contact value, as a dropped connection would leave it.
			reply:        `<Envelope><Key>` + secretKey + `</Key><Contact><PhoneNumber>` + contactPhone + `</PhoneNumber><PersonName>` + contactName,
			wantResponse: true,
		},
		{
			name:         "response is an error reply",
			wantMessage:  "error-response",
			reply:        errorReply(),
			wantResponse: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hook := captureLogs(t)

			a := API{Key: secretKey, Password: secretPassword, Account: secretAccount, Meter: secretMeter}

			var sentBody string
			if tt.reply == "" {
				a.FedExURL = "http://fedex.invalid"
				a.HttpClient = &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					b, _ := io.ReadAll(r.Body)
					sentBody = string(b)
					// A transport error that carries the credentials must not leak them either.
					return nil, fmt.Errorf("connection reset while sending key %s", secretKey)
				})}
			} else {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					b, _ := io.ReadAll(r.Body)
					sentBody = string(b)
					w.Header().Set("Content-Type", "text/xml")
					_, _ = w.Write([]byte(tt.reply))
				}))
				defer srv.Close()
				a.FedExURL = srv.URL
			}

			err := a.makeRequestAndUnmarshalResponse("/ship/v26", redactionTestEnvelope(t, a), &models.ShipResponseEnvelope{})
			require.Error(t, err)

			// The request sent to FedEx still carries the real values.
			for _, v := range append(append([]string{}, credentialValues...), contactValues...) {
				assert.Contains(t, sentBody, v, "request sent to FedEx must not be redacted")
			}

			entries := hook.AllEntries()
			require.Len(t, entries, 1)
			entry := entries[0]
			assert.Equal(t, tt.wantMessage, entry.Message)
			assert.Equal(t, logrus.ErrorLevel, entry.Level)

			formatted, err := (&logrus.JSONFormatter{}).Format(entry)
			require.NoError(t, err)
			logged := string(formatted) + fmt.Sprintf(" %v %+v", entry.Data, entry.Data)

			for _, v := range credentialValues {
				assert.NotContains(t, logged, v, "credential leaked into %s log", tt.wantMessage)
			}
			for _, v := range contactValues {
				assert.NotContains(t, logged, v, "contact detail leaked into %s log", tt.wantMessage)
			}

			// The request is still logged, with only the sensitive values masked.
			request, ok := entry.Data["request"].(string)
			require.True(t, ok, "request field should be a string")
			for _, element := range []string{"q0:Key", "q0:Password", "q0:AccountNumber", "q0:MeterNumber", "q0:PersonName", "q0:PhoneNumber", "q0:EMailAddress", "q0:EmailAddress", "q0:StreetLines"} {
				assert.Contains(t, request, "<"+element+">"+redact.Redacted+"</"+element+">")
			}
			assert.Contains(t, request, "q0:ProcessShipmentRequest")
			assert.Contains(t, request, "<q0:City>Santa Monica</q0:City>")
			assert.Contains(t, request, "<q0:PostalCode>90404</q0:PostalCode>")
			assert.Contains(t, request, "<q0:ServiceType>FEDEX_GROUND</q0:ServiceType>")

			if tt.wantResponse {
				response, ok := entry.Data["response"].(string)
				require.True(t, ok, "response field should be a string")
				assert.Contains(t, response, redact.Redacted)
			} else {
				assert.NotContains(t, entry.Data, "response")
			}
		})
	}
}

func TestMakeRequestTrackingNumberNotFoundIsNotLogged(t *testing.T) {
	hook := captureLogs(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<Envelope><Body><ProcessShipmentReply><HighestSeverity>ERROR</HighestSeverity>` +
			`<Notifications><Severity>ERROR</Severity><Message>This tracking number cannot be found. Please check the number or contact the sender.</Message></Notifications>` +
			`</ProcessShipmentReply></Body></Envelope>`))
	}))
	defer srv.Close()

	a := API{Key: secretKey, Password: secretPassword, Account: secretAccount, Meter: secretMeter, FedExURL: srv.URL}
	err := a.makeRequestAndUnmarshalResponse("/ship/v26", redactionTestEnvelope(t, a), &models.ShipResponseEnvelope{})

	require.Error(t, err)
	assert.Empty(t, hook.AllEntries())
}

func TestMakeRequestReturnedErrorIsUnchanged(t *testing.T) {
	captureLogs(t)

	transportErr := errors.New("dial tcp: connection refused")
	a := API{
		Key: secretKey, Password: secretPassword, Account: secretAccount, Meter: secretMeter,
		FedExURL: "http://fedex.invalid",
		HttpClient: &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
			return nil, transportErr
		})},
	}

	err := a.makeRequestAndUnmarshalResponse("/ship/v26", redactionTestEnvelope(t, a), &models.ShipResponseEnvelope{})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "post xml: ")
	assert.Contains(t, err.Error(), transportErr.Error())
}
