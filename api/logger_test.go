package api

import (
	"encoding/xml"
	"strings"
	"testing"

	"github.com/happyreturns/fedex/models"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
)

func TestRedactLogrusFields(t *testing.T) {
	a := testAPIWithClient(nil)
	env := piiRequest(t, a)
	wantXML := func(e *models.Envelope) string {
		redacted := e.RedactedCopy()
		b, err := xml.Marshal(&redacted)
		if err != nil {
			t.Fatalf("marshal: %s", err)
		}
		return string(b)
	}

	tests := []struct {
		name     string
		original logrus.Fields
		config   map[string]map[string]interface{}
		site     string
		redacted logrus.Fields
	}{
		{
			name:     "no site match",
			original: logrus.Fields{"url": "/x", "response": "body"},
			config:   map[string]map[string]interface{}{"other-site": {"response": true}},
			site:     "error-response",
			redacted: logrus.Fields{"url": "/x", "response": "body"},
		},
		{
			name:     "use boolean to redact the whole field",
			original: logrus.Fields{"url": "/x", "response": "body"},
			config:   map[string]map[string]interface{}{"error-response": {"response": true}},
			site:     "error-response",
			redacted: logrus.Fields{"url": "/x", "response": models.Redacted},
		},
		{
			name:     "false boolean leaves the field",
			original: logrus.Fields{"response": "body"},
			config:   map[string]map[string]interface{}{"error-response": {"response": false}},
			site:     "error-response",
			redacted: logrus.Fields{"response": "body"},
		},
		{
			name:     "configured field not in the log fields",
			original: logrus.Fields{"url": "/x"},
			config:   map[string]map[string]interface{}{"error-response": {"request": RedactEnvelope}},
			site:     "error-response",
			redacted: logrus.Fields{"url": "/x"},
		},
		{
			name:     "envelope field is logged as XML of its redacted copy",
			original: logrus.Fields{"url": "/x", "request": env},
			config:   map[string]map[string]interface{}{"error-response": {"request": RedactEnvelope}},
			site:     "error-response",
			redacted: logrus.Fields{"url": "/x", "request": wantXML(env)},
		},
		{
			name:     "envelope field without site config is still redacted",
			original: logrus.Fields{"request": env},
			config:   map[string]map[string]interface{}{},
			site:     "error-response",
			redacted: logrus.Fields{"request": wantXML(env)},
		},
		{
			name:     "envelope mode on a field that is not an envelope redacts the whole field",
			original: logrus.Fields{"request": "<raw>secret</raw>"},
			config:   map[string]map[string]interface{}{"error-response": {"request": RedactEnvelope}},
			site:     "error-response",
			redacted: logrus.Fields{"request": models.Redacted},
		},
		{
			name:     "nil envelope is never logged raw",
			original: logrus.Fields{"request": (*models.Envelope)(nil)},
			config:   map[string]map[string]interface{}{"error-response": {"request": RedactEnvelope}},
			site:     "error-response",
			redacted: logrus.Fields{"request": models.Redacted},
		},
		{
			name:     "unsupported config type (shipping's string array) redacts the whole field",
			original: logrus.Fields{"request": "<raw>secret</raw>"},
			config:   map[string]map[string]interface{}{"error-response": {"request": []string{"Key"}}},
			site:     "error-response",
			redacted: logrus.Fields{"request": models.Redacted},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			before := len(test.original)

			redactedActual := RedactLogrusFields(test.original, test.config, test.site)

			assert.Equal(t, test.redacted, redactedActual)
			assert.Len(t, test.original, before, "the input fields must not be modified")
		})
	}
}

func TestRedactLogrusFieldsDoesNotModifyInputOrEnvelope(t *testing.T) {
	a := testAPIWithClient(nil)
	env := piiRequest(t, a)
	before, _ := xml.Marshal(env)
	fields := logrus.Fields{"request": env}

	RedactLogrusFields(fields, RedactLogConfigBySite, LogSiteErrorResponse)

	assert.Same(t, env, fields["request"], "the input field must still hold the original envelope")
	after, _ := xml.Marshal(env)
	assert.Equal(t, string(before), string(after), "the original envelope must not be modified")
}

// Every log site that logs the request must be configured to redact it, and
// the redacted output must not contain any credential or PII.
func TestRedactLogConfigBySiteCoversRequestLogSites(t *testing.T) {
	a := testAPIWithClient(nil)
	env := piiRequest(t, a)

	for _, site := range []string{LogSiteErrorPostingXML, LogSiteErrorParsingXML, LogSiteErrorResponse} {
		t.Run(site, func(t *testing.T) {
			assert.Equal(t, RedactEnvelope, RedactLogConfigBySite[site]["request"])

			got, ok := RedactLogrusFields(logrus.Fields{"request": env}, RedactLogConfigBySite, site)["request"].(string)
			assert.True(t, ok, "redacted request must be a string")
			assertNoSecrets(t, got)
			assert.Contains(t, got, models.Redacted)
			assert.True(t, strings.Contains(got, "CreatePickupRequest"), "the redacted request should keep its structure")
		})
	}
}

func TestRedactedEnvelopeXMLNeverReturnsRawForUnredactableValues(t *testing.T) {
	tests := []struct {
		name  string
		value interface{}
	}{
		{name: "nil", value: nil},
		{name: "nil envelope pointer", value: (*models.Envelope)(nil)},
		{name: "string", value: "<Key>secret</Key>"},
		{name: "bytes", value: []byte("<Key>secret</Key>")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, models.Redacted, redactedEnvelopeXML(test.value))
		})
	}
}
