package api

import (
	"encoding/xml"

	"github.com/happyreturns/fedex/models"
	"github.com/sirupsen/logrus"
)

// Log sites (the message of each error log entry) that carry the request.
const (
	LogSiteErrorPostingXML = "error-posting-xml"
	LogSiteErrorParsingXML = "error-parsing-xml"
	LogSiteErrorResponse   = "error-response"
)

// RedactMode says how a logrus field that holds a request envelope is redacted.
type RedactMode int

const (
	// RedactEnvelope renders a *models.Envelope field as XML of its redacted
	// copy (Envelope.RedactedCopy): the credentials, client detail and contact
	// PII listed in models' sensitiveFields are replaced by models.Redacted.
	RedactEnvelope RedactMode = iota + 1
)

/*
RedactLogConfigBySite is a config map to decide, for a log site, what logrus
fields in the log we want to redact. It mirrors RedactLogConfigByPath in
happyreturns/shipping (client/logger.go), keyed by log site instead of URL path.

  - If we want to redact the entire field, use a boolean
  - If the field holds a request envelope, use RedactEnvelope to log a redacted
    copy of it as XML

Shipping also accepts a string array of (nested) JSON keys to redact. That is
not supported here because the request is XML and is redacted as a struct, not
by scrubbing a string.

A value of any other type redacts the entire field.
*/
var RedactLogConfigBySite = map[string]map[string]interface{}{
	LogSiteErrorPostingXML: {"request": RedactEnvelope},
	LogSiteErrorParsingXML: {"request": RedactEnvelope},
	LogSiteErrorResponse:   {"request": RedactEnvelope},
}

// RedactLogrusFields returns a copy of logrusFields redacted for a log site
// with the config. The input is not modified.
//
// A field holding a request envelope is always rendered from its redacted
// copy, even if the site has no config for it, so a new log site cannot log a
// raw envelope by omission. The raw request XML is never used as a fallback:
// if a redacted copy cannot be produced the field becomes models.Redacted.
func RedactLogrusFields(logrusFields logrus.Fields, redactConfigBySite map[string]map[string]interface{}, site string) logrus.Fields {
	// Copy the logrus fields
	logrusFieldsCopied := make(logrus.Fields, len(logrusFields))
	for fieldKey, fieldValue := range logrusFields {
		logrusFieldsCopied[fieldKey] = fieldValue
	}

	for field, config := range redactConfigBySite[site] {
		value, ok := logrusFieldsCopied[field]
		if !ok {
			continue
		}
		switch v := config.(type) {
		case bool:
			if v {
				logrusFieldsCopied[field] = models.Redacted
			}
		case RedactMode:
			if v == RedactEnvelope {
				logrusFieldsCopied[field] = redactedEnvelopeXML(value)
			} else {
				logrusFieldsCopied[field] = models.Redacted
			}
		default:
			logrusFieldsCopied[field] = models.Redacted
		}
	}

	for field, value := range logrusFieldsCopied {
		switch value.(type) {
		case *models.Envelope, models.Envelope:
			logrusFieldsCopied[field] = redactedEnvelopeXML(value)
		}
	}

	return logrusFieldsCopied
}

// redactedEnvelopeXML returns the XML of the redacted copy of an envelope
// (a *models.Envelope or models.Envelope) for logging. The original envelope,
// and the XML sent to FedEx, are untouched. It never panics, as it is only
// called from error paths, and returns models.Redacted for anything it cannot
// redact.
func redactedEnvelopeXML(value interface{}) (out string) {
	defer func() {
		if r := recover(); r != nil {
			out = models.Redacted
		}
	}()

	var envelope models.Envelope
	switch v := value.(type) {
	case *models.Envelope:
		if v == nil {
			return models.Redacted
		}
		envelope = *v
	case models.Envelope:
		envelope = v
	default:
		return models.Redacted
	}

	redacted := envelope.RedactedCopy()
	b, err := xml.Marshal(&redacted)
	if err != nil {
		return models.Redacted
	}
	return string(b)
}
