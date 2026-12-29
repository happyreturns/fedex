// Package redact removes credentials and contact details from FedEx SOAP payloads before they are logged.
package redact

import (
	"regexp"
	"strings"
)

// Redacted replaces every sensitive value.
const Redacted = "[REDACTED]"

// credentialElements are XML element names whose values are never logged.
var credentialElements = []string{
	"Key",
	"Password",
	"AccountNumber",
	"MeterNumber",
}

// contactElements are XML element names holding shipper and recipient contact
// details. Matching ignores case, so EMailAddress also covers EmailAddress.
var contactElements = []string{
	"PersonName",
	"CompanyName",
	"PhoneNumber",
	"EMailAddress",
	"StreetLines",
	"SenderEMailAddress",
	"SenderContactName",
	"OriginatorName",
	"DeliverySignatureName",
}

var sensitiveElement = buildPattern(credentialElements, contactElements)

// buildPattern returns a regexp matching a sensitive element and its value, e.g.
// <q0:Key>secret</q0:Key>. It has three groups, so XML can keep the tags (1 and
// 3) and replace only the value (2):
//
//	(?is)                  ignore case; let . match newlines
//	(<(?:[\w.-]+:)?        1: "<" and an optional namespace prefix, e.g. "q0:"
//	  (?:Key|Password|...)    one of names, matched in full
//	  (?:\s[^>]*)?>)         optional attributes, then ">"
//	([^<]+)                2: the value: everything up to the next "<"
//	(</|$)                 3: the closing tag, or the end of a truncated payload
func buildPattern(lists ...[]string) *regexp.Regexp {
	var names []string
	for _, list := range lists {
		for _, name := range list {
			names = append(names, regexp.QuoteMeta(name))
		}
	}
	return regexp.MustCompile(`(?is)(<(?:[\w.-]+:)?(?:` + strings.Join(names, "|") + `)(?:\s[^>]*)?>)([^<]+)(</|$)`)
}

// XML returns s with the text of every sensitive element replaced by Redacted.
// Empty elements are left empty, so a missing value stays visible in the log.
func XML(s string) string {
	return sensitiveElement.ReplaceAllString(s, "${1}"+Redacted+"${3}")
}

// Values returns s with every literal occurrence of each secret replaced by
// Redacted. Empty secrets are skipped.
func Values(s string, secrets ...string) string {
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		s = strings.ReplaceAll(s, secret, Redacted)
	}
	return s
}
